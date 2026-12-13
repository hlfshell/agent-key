package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agentkey/internal/attention"
	"agentkey/internal/lights"
	"agentkey/internal/setup"
)

type lightPreferences struct {
	config  lights.Config
	path    string
	preview attention.State
	until   time.Time
	dnd     bool
}

type savedLights struct {
	lights.Config
	PressDefaultsVersion int `json:"press_defaults_version"`
}

func loadLightPreferences() (lightPreferences, error) {
	prefs := lightPreferences{config: lights.Defaults()}
	dir, err := os.UserConfigDir()
	if err != nil {
		return prefs, err
	}
	prefs.path = filepath.Join(dir, "agent-key", "lights.json")
	data, err := os.ReadFile(prefs.path)
	if os.IsNotExist(err) {
		return prefs, nil
	}
	if err != nil {
		return prefs, err
	}
	var saved savedLights
	if err = json.Unmarshal(data, &saved); err != nil {
		return prefs, err
	}
	if err = saved.Validate(); err != nil {
		return prefs, err
	}
	if saved.PressDefaultsVersion == 0 {
		// Older installs saved "priority" when the user only changed a color.
		// Preserve other button choices and all lighting preferences.
		for _, state := range []attention.State{attention.Idle, attention.Working} {
			style := saved.States[state]
			if style.Press == "priority" {
				style.Press = prefs.config.States[state].Press
				saved.States[state] = style
			}
		}
	}
	prefs.config = saved.Config
	return prefs, nil
}

func (s *linuxService) RGB() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, _ := s.queue.Dashboard()
	if time.Now().Before(s.lights.until) {
		state = s.lights.preview
	}
	style := s.lights.config.States[state]
	if s.lights.dnd {
		style.Effect = "off"
	}
	if style.RGB == "" {
		return ""
	}
	return s.lights.config.Frame(style)
}

func (s *linuxService) handleLights(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s.mu.Lock()
		config := s.lights.config
		s.mu.Unlock()
		writeJSON(w, config)
		return
	}
	var input struct {
		Config  lights.Config   `json:"config"`
		Save    bool            `json:"save"`
		Preview attention.State `json:"preview"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input); err != nil {
		http.Error(w, "Invalid light settings", http.StatusBadRequest)
		return
	}
	if err := input.Config.Validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if _, ok := input.Config.States[input.Preview]; input.Preview != "" && !ok {
		http.Error(w, "Unknown preview state", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if input.Save {
		if s.lights.path == "" {
			http.Error(w, "No settings directory available", http.StatusInternalServerError)
			return
		}
		data, _ := json.MarshalIndent(savedLights{Config: input.Config, PressDefaultsVersion: 1}, "", "  ")
		if err := setup.AtomicWrite(s.lights.path, append(data, '\n')); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	s.lights.config = input.Config
	if input.Preview != "" {
		style := input.Config.States[input.Preview]
		duration := time.Duration(max(2000, style.Period)) * time.Millisecond
		s.lights.preview, s.lights.until = input.Preview, time.Now().Add(duration)
	}
	w.WriteHeader(http.StatusNoContent)
}

type codexTitleIndex struct {
	path  string
	mtime time.Time
	size  int64
	items map[string]string
}

func (idx *codexTitleIndex) refresh() {
	info, err := os.Stat(idx.path)
	if errors.Is(err, os.ErrNotExist) {
		idx.items, idx.mtime, idx.size = nil, time.Time{}, 0
	}
	if err != nil || (info.ModTime().Equal(idx.mtime) && info.Size() == idx.size) {
		return
	}
	f, err := os.Open(idx.path)
	if err != nil {
		return
	}
	defer f.Close()
	// The file is an append-only index. For a large history, read its newest
	// entries and skip the partial first record at the seek boundary.
	reader := bufio.NewReader(f)
	const limit = 4 << 20
	if info.Size() > limit {
		if _, err := f.Seek(-limit, io.SeekEnd); err != nil {
			return
		}
		_, _ = reader.ReadString('\n')
	}
	titles := make(map[string]string)
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		var entry struct {
			ID    string `json:"id"`
			Title string `json:"thread_name"`
		}
		if json.Unmarshal(scanner.Bytes(), &entry) == nil && entry.ID != "" {
			entry.Title = strings.TrimSpace(strings.NewReplacer("\x00", "", "\n", " ", "\r", " ").Replace(entry.Title))
			runes := []rune(entry.Title)
			if len(runes) > 240 {
				entry.Title = string(runes[:240])
			}
			titles[entry.ID] = entry.Title
		}
	}
	if scanner.Err() == nil {
		idx.items, idx.mtime, idx.size = titles, info.ModTime(), info.Size()
	}
}

func newCodexTitleIndex() codexTitleIndex {
	home, _ := os.UserHomeDir()
	return codexTitleIndex{path: filepath.Join(fallbackEnv("CODEX_HOME", filepath.Join(home, ".codex")), "session_index.jsonl")}
}

func (s *linuxService) title(row attention.Session) string {
	if row.Agent == "codex" && row.Title == "" {
		if title := s.titles.items[row.Session]; title != "" {
			return title
		}
	}
	return row.Name()
}
