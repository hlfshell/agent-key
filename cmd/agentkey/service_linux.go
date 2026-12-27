package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"agentkey/internal/attention"
	"agentkey/internal/device"
	"agentkey/internal/lights"
	"golang.org/x/sys/unix"
)

//go:embed dashboard/*.html dashboard/*.css dashboard/*.js dashboard/fonts/*.woff2
var dashboardFiles embed.FS

//go:embed dashboard/desktop.py
var desktopLauncher string

type linuxRequest struct {
	Command string
	Event   attention.Event
}

type linuxResponse struct {
	PID         int
	Port        string
	Board       string
	State       attention.State
	Pending     int
	Desktop     linuxDesktop
	Sessions    int    `json:",omitempty"`
	Unlinked    int    `json:",omitempty"`
	Diagnostics string `json:",omitempty"`
	URL         string
	Error       string
}

type linuxService struct {
	port          string
	ctx           context.Context
	mu            sync.Mutex
	queue         attention.Queue
	board         string
	rgbSupported  bool
	desktop       linuxDesktop
	links         map[[3]string]linuxWindow
	last          map[string][3]string
	lastPress     time.Time
	closedWindows map[[3]string]string
	lights        lightPreferences
	titles        codexTitleIndex
	cancel        context.CancelFunc
	notice        string
	url           string
	inputs        chan bool
}

func (s *linuxService) LED() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, _ := s.queue.Dashboard()
	return string(state)
}

func (s *linuxService) RGBSupport(supported bool) {
	s.mu.Lock()
	s.rgbSupported = supported
	s.mu.Unlock()
}

func (s *linuxService) Device(status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.board != status {
		s.board = status
		fmt.Println(status)
	}
}

// Probe the helper's environment, which can differ from the calling shell.
func dashboardDiagnostics() string {
	if os.Getenv("AGENT_KEY_BROWSER") == "1" {
		return "browser mode (AGENT_KEY_BROWSER=1)"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-c", desktopLauncher, "doctor")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "GTK check timed out"
	}
	if err != nil && len(out) == 0 {
		return "cannot run Python desktop check: " + err.Error()
	}
	return strings.TrimSpace(string(out))
}

func (s *linuxService) openDashboard() { s.launchDesktop("show") }

func (s *linuxService) launchDesktop(action string) {
	go func() {
		if os.Getenv("AGENT_KEY_BROWSER") != "1" {
			cmd := exec.CommandContext(s.ctx, "python3", "-c", desktopLauncher, action)
			cmd.Stdin = strings.NewReader(s.url + "\n")
			cmd.Stderr = os.Stderr
			cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
			cmd.WaitDelay = 2 * time.Second
			if err := cmd.Run(); err == nil || s.ctx.Err() != nil {
				return
			}
		}
		if action == "show" {
			if err := exec.Command("xdg-open", s.url).Run(); err != nil {
				fmt.Fprintln(os.Stderr, "Open the agent-key URL printed by the helper:", err)
			}
		}
	}()
}

func (s *linuxService) Input(press bool) {
	select {
	case s.inputs <- press:
	default:
	}
}

func (s *linuxService) next(state attention.State, rows []attention.Session) (attention.Session, string, bool) {
	action := s.lights.config.States[state].Press
	previous := s.last[action]
	// A new alert starts a fresh priority cycle, even if this same window
	// was the last finished session visited.
	if state == attention.Waiting && (action == "priority" || action == "waiting") {
		for _, candidate := range rows {
			if candidate.State == attention.Waiting && candidate.Since.After(s.lastPress) {
				previous = [3]string{}
				break
			}
		}
	}
	row, ok := attention.NextSession(rows, action, previous)
	return row, action, ok
}

func (s *linuxService) handleInput(press bool) {
	s.mu.Lock()
	s.notice = ""
	ref, linked := linuxWindow{}, false
	if press {
		session, action, ok := s.next(s.queue.Dashboard())
		// A question can arrive before the first periodic window scan.
		// Refresh outside the lock, then reselect in case it was answered.
		if ok {
			if _, linked := s.sessionWindow(session); !linked {
				s.mu.Unlock()
				s.refreshDesktop()
				s.mu.Lock()
				session, action, ok = s.next(s.queue.Dashboard())
			}
		}
		if action == "none" {
			s.mu.Unlock()
			return
		}
		if ok {
			s.last[action] = session.Key()
			s.lastPress = time.Now()
			ref, linked = s.sessionWindow(session)
			if !linked {
				s.notice = "Choose a window for " + s.title(session) + "."
			}
		}
	}
	s.mu.Unlock()
	if linked && s.focusWindow(ref) == nil {
		return
	}
	s.openDashboard()
}

func (s *linuxService) focusWindow(ref linuxWindow) error {
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	if err := s.desktop.focus(ctx, ref); err != nil {
		s.mu.Lock()
		s.notice = err.Error()
		s.mu.Unlock()
		return err
	}
	return nil
}

// sessionWindow is called with the service lock held.
func (s *linuxService) sessionWindow(row attention.Session) (linuxWindow, bool) {
	if ref, ok := s.links[row.Key()]; ok {
		return ref, true
	}
	seen := make(map[[3]string]bool)
	for row.Parent != "" && !seen[row.Key()] {
		seen[row.Key()] = true
		if ref, ok := s.links[row.ParentKey()]; ok {
			return ref, true
		}
		parent, ok := s.queue.Parent(row)
		if !ok {
			break
		}
		row = parent
	}
	return linuxWindow{}, false
}

// Refresh bindings even when the dashboard is closed. A missing window is
// independent from an agent closing its thread.
func (s *linuxService) refreshDesktop() {
	s.mu.Lock()
	s.titles.refresh()
	_, sessions := s.queue.Dashboard()
	links := make(map[[3]string]linuxWindow, len(s.links))
	for id, ref := range s.links {
		links[id] = ref
	}
	s.mu.Unlock()
	if len(sessions) == 0 && len(links) == 0 {
		return
	}

	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	rows, err := s.desktop.windows(ctx)
	if err != nil {
		return
	}
	windows := make(map[string]linuxWindow, len(rows))
	for _, row := range rows {
		windows[row.ID] = row
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for id, ref := range links {
		if s.links[id] != ref {
			continue
		}
		current, ok := windows[ref.ID]
		if !ok || current.PID != ref.PID || current.birth != ref.birth {
			s.closedWindows[id] = ref.Title
			delete(s.links, id)
		} else {
			s.links[id] = current
		}
	}
	_, sessions = s.queue.Dashboard()
	for _, row := range sessions {
		key := row.Key()
		if _, exists := s.links[key]; exists || s.closedWindows[key] != "" || row.Parent != "" || row.Env == "Demo" {
			continue
		}
		if row.Title == "" && row.Agent == "codex" {
			row.Title = s.titles.items[row.Session]
		}
		if ref, ok := uniqueWindow(row, rows, func(w linuxWindow) (string, string) { return w.Title, w.App }); ok {
			s.links[key] = ref
		}
	}
}

func (s *linuxService) request(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(time.Second))
	var req linuxRequest
	if err := json.NewDecoder(io.LimitReader(conn, 256<<10)).Decode(&req); err != nil {
		return
	}
	s.mu.Lock()
	now := time.Now()
	s.queue.Expire(now)
	res := linuxResponse{PID: os.Getpid(), Port: s.port}
	switch req.Command {
	case "status", "doctor", "quit":
	case "show":
		s.notice = ""
		res.URL = s.url
	case "event":
		if !req.Event.Valid() {
			res.Error = "invalid event"
		} else {
			if req.Event.Kind == "disconnect" {
				_, rows := s.queue.Dashboard()
				for _, row := range rows {
					if row.Key() == (attention.Session{Event: req.Event}).Key() && !req.Event.At.Before(row.At) {
						delete(s.links, row.Key())
						delete(s.closedWindows, row.Key())
						s.notice = s.title(row) + " disconnected."
						break
					}
				}
			}
			s.queue.Apply(req.Event, now)
		}
	case "demo", "clear":
		event := attention.Event{Agent: "codex", Env: "Demo", Session: "agent-key-demo", Title: "agent-key test alert", Kind: "disconnect", At: now}
		s.queue.Apply(event, now)
		if req.Command == "demo" {
			event.Kind, event.At = "ask", now.Add(time.Nanosecond)
			// Give each simulated request a new ID just like a real harness.
			event.Request = event.At.Format(time.RFC3339Nano)
			s.queue.Apply(event, now)
		}
	case "press", "touch":
		s.Input(req.Command == "press")
	default:
		res.Error = "unknown command"
	}
	state, rows := s.queue.Dashboard()
	res.State = state
	if req.Command == "doctor" {
		res.Sessions = len(rows)
		for _, row := range rows {
			if _, ok := s.sessionWindow(row); !ok {
				res.Unlinked++
			}
		}
	}
	res.Board, res.Pending, res.Desktop = s.board, s.queue.Pending(), s.desktop
	s.mu.Unlock()
	if req.Command == "doctor" {
		conn.SetWriteDeadline(time.Now().Add(4 * time.Second))
		res.Diagnostics = dashboardDiagnostics()
	}
	if req.Command == "show" {
		s.openDashboard()
	}
	_ = json.NewEncoder(conn).Encode(res)
	if req.Command == "quit" && s.cancel != nil {
		s.cancel()
	}
}

type dashboardRow struct {
	Key          [3]string       `json:"key"`
	Title        string          `json:"title"`
	Parent       string          `json:"parent,omitempty"`
	Agent        string          `json:"agent"`
	Env          string          `json:"env"`
	State        attention.State `json:"state"`
	Status       string          `json:"status"`
	Window       string          `json:"window,omitempty"`
	ClosedWindow string          `json:"closed_window,omitempty"`
	Since        time.Time       `json:"since"`
}

func (s *linuxService) dashboardState(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, rows := s.queue.Dashboard()
	snapshot := struct {
		State      attention.State `json:"state"`
		Status     string          `json:"status"`
		Board      string          `json:"board"`
		Notice     string          `json:"notice"`
		Sessions   []dashboardRow  `json:"sessions"`
		Next       string          `json:"next"`
		NextWindow string          `json:"next_window"`
		DND        bool            `json:"dnd"`
		RGB        bool            `json:"rgb"`
	}{State: state, Status: state.Label(), Board: s.board, Notice: s.notice,
		Sessions: make([]dashboardRow, 0, len(rows)), DND: s.lights.dnd, RGB: s.rgbSupported}
	if next, _, ok := s.next(state, rows); ok {
		ref, _ := s.sessionWindow(next)
		snapshot.Next, snapshot.NextWindow = s.title(next), ref.Title
	}
	for _, row := range rows {
		id := row.Key()
		ref, _ := s.sessionWindow(row)
		snapshot.Sessions = append(snapshot.Sessions, dashboardRow{
			Key: id, Title: s.title(row), Agent: row.AgentName(), Env: row.Env, State: row.State, Status: row.AlertLabel(),
			Parent: row.Parent, Window: ref.Title, ClosedWindow: s.closedWindows[id], Since: row.Since,
		})
	}
	writeJSON(w, snapshot)
}

func (s *linuxService) handleAction(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Kind string    `json:"kind"`
		Key  [3]string `json:"key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input); err != nil {
		http.Error(w, "Invalid action", http.StatusBadRequest)
		return
	}
	switch input.Kind {
	case "focus":
		s.mu.Lock()
		var ref linuxWindow
		var ok bool
		_, rows := s.queue.Dashboard()
		for _, row := range rows {
			if row.Key() == input.Key {
				ref, ok = s.sessionWindow(row)
				break
			}
		}
		s.mu.Unlock()
		if !ok {
			http.Error(w, "Choose a window first", http.StatusConflict)
			return
		}
		if err := s.focusWindow(ref); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
	case "dismiss":
		s.mu.Lock()
		dismissed := s.queue.Dismiss(input.Key, time.Now())
		if dismissed {
			delete(s.links, input.Key)
			delete(s.closedWindows, input.Key)
		}
		s.mu.Unlock()
		if !dismissed {
			http.Error(w, "Session no longer available", http.StatusNotFound)
			return
		}
	case "dnd":
		s.mu.Lock()
		s.lights.dnd = !s.lights.dnd
		s.mu.Unlock()
	case "quit":
		defer s.cancel()
	default:
		http.Error(w, "Unknown action", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(data)
}

func (s *linuxService) handleWindows(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	windows, err := s.desktop.windows(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if windows == nil {
		windows = []linuxWindow{}
	}
	writeJSON(w, windows)
}

func (s *linuxService) handleLink(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Key    [3]string `json:"key"`
		Window string    `json:"window"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input); err != nil {
		http.Error(w, "invalid window link", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	windows, err := s.desktop.windows(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	for _, window := range windows {
		if window.ID != input.Window {
			continue
		}
		s.mu.Lock()
		_, sessions := s.queue.Dashboard()
		for _, row := range sessions {
			if row.Key() == input.Key {
				s.links[input.Key] = window
				delete(s.closedWindows, input.Key)
				s.notice = ""
				s.mu.Unlock()
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		s.mu.Unlock()
		break
	}
	http.Error(w, "the window or session is no longer available", http.StatusConflict)
}

func dashboardHandler(s *linuxService, address, token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", s.dashboardState)
	mux.HandleFunc("GET /api/windows", s.handleWindows)
	mux.HandleFunc("POST /api/link", s.handleLink)
	mux.HandleFunc("GET /api/lights", s.handleLights)
	mux.HandleFunc("GET /api/defaults", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, lights.Defaults()) })
	mux.HandleFunc("GET /fonts/{name}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, dashboardFiles, "dashboard/fonts/"+r.PathValue("name"))
	})
	mux.HandleFunc("PUT /api/lights", s.handleLights)
	mux.HandleFunc("POST /api/action", s.handleAction)
	for _, asset := range []string{"index.html", "dashboard.css", "dashboard.js"} {
		path := "/" + asset
		if asset == "index.html" {
			path = "/{$}"
		}
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, dashboardFiles, "dashboard/"+asset)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != address {
			http.Error(w, "invalid host", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Agent-Key")), []byte(token)) != 1 {
				http.Error(w, "reopen agent-key to reconnect", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		mux.ServeHTTP(w, r)
	})
}

func listenLinux() (net.Listener, func(), error) {
	dir, err := linuxDirectory()
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		return nil, nil, fmt.Errorf("%s must be a private directory owned by your account", dir)
	}
	path := filepath.Join(dir, "events.sock")
	lock, err := os.OpenFile(filepath.Join(dir, "helper.lock"), os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, nil, err
	}
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		lock.Close()
		return nil, nil, fmt.Errorf("could not acquire the agent-key helper lock: %w", err)
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			lock.Close()
			return nil, nil, fmt.Errorf("%s is not a socket", path)
		}
		if err := os.Remove(path); err != nil {
			lock.Close()
			return nil, nil, err
		}
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		lock.Close()
		return nil, nil, err
	}
	return listener, func() { listener.Close(); lock.Close() }, nil
}

func serveLinux(ctx context.Context, port string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ipc, cleanup, err := listenLinux()
	if err != nil {
		return err
	}
	defer cleanup()
	web, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer web.Close()
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return err
	}
	token, address := hex.EncodeToString(key[:]), web.Addr().String()
	prefs, err := loadLightPreferences()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Light settings:", err)
	}
	s := &linuxService{ctx: ctx, port: port, cancel: cancel, desktop: detectLinuxDesktop(), board: "Looking for NeoKey",
		links: make(map[[3]string]linuxWindow), closedWindows: make(map[[3]string]string), last: make(map[string][3]string),
		lights: prefs, titles: newCodexTitleIndex(), url: "http://" + address + "/#" + token, inputs: make(chan bool, 8)}
	go func() {
		tick := time.NewTicker(1500 * time.Millisecond)
		defer tick.Stop()
		for {
			s.refreshDesktop()
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	server := &http.Server{Handler: dashboardHandler(s, address, token), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 10 * time.Second}
	defer server.Close()
	go func() {
		if err := server.Serve(web); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintln(os.Stderr, "Dashboard:", err)
			ipc.Close()
		}
	}()
	go device.Monitor(ctx, s, port)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case press := <-s.inputs:
				s.handleInput(press)
			}
		}
	}()
	go func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				ipc.Close()
				return
			case now := <-tick.C:
				s.mu.Lock()
				s.queue.Expire(now)
				_, rows := s.queue.Dashboard()
				active := make(map[[3]string]bool, len(rows))
				for _, row := range rows {
					active[row.Key()] = true
				}
				for id := range s.closedWindows {
					if !active[id] {
						delete(s.closedWindows, id)
					}
				}
				for id := range s.links {
					if !active[id] {
						delete(s.links, id)
					}
				}
				s.mu.Unlock()
			}
		}
	}()
	fmt.Println("agent-key dashboard:", s.url)
	s.launchDesktop("tray")
	for {
		conn, err := ipc.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go s.request(conn)
	}
}
