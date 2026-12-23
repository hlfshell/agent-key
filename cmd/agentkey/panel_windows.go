package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"agentkey/internal/attention"
	"golang.org/x/sys/windows"
)

var user32 = windows.NewLazySystemDLL("user32.dll")
var gdi32 = windows.NewLazySystemDLL("gdi32.dll")
var postMessage = user32.NewProc("PostMessageW")
var showWindow = user32.NewProc("ShowWindow")
var createWindow = user32.NewProc("CreateWindowExW")
var defWindowProc = user32.NewProc("DefWindowProcW")
var moveWindow = user32.NewProc("MoveWindow")
var sendMessage = user32.NewProc("SendMessageW")
var invalidate = user32.NewProc("InvalidateRect")

func wide(s string) *uint16 { return windows.StringToUTF16Ptr(s) }

type windowClass struct {
	Style                              uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
}
type message struct {
	Window         uintptr
	ID             uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}

type dashboard struct {
	state attention.State
	rows  []attention.Session
	board string
	quiet bool
}
type linkedWindow struct {
	ref  attention.WindowRef
	used time.Time
}

type panel struct {
	window   uintptr
	done     chan struct{}
	mu       sync.Mutex
	model    dashboard
	requests []attention.Session
}

const (
	refreshPanel = 0x8001
	showPanel    = 0x8002
	focusSession = 0x8003
	closePanel   = 0x8005
)

func (p *panel) update(state attention.State, rows []attention.Session, board string, quiet bool) {
	p.mu.Lock()
	p.model = dashboard{state, rows, board, quiet}
	p.mu.Unlock()
	postMessage.Call(p.window, refreshPanel, 0, 0)
}

func (p *panel) open() { postMessage.Call(p.window, showPanel, 0, 0) }

func (p *panel) close() {
	postMessage.Call(p.window, closePanel, 0, 0)
	select {
	case <-p.done:
	case <-time.After(time.Second):
	}
}

func (p *panel) focus(session attention.Session) {
	p.mu.Lock()
	p.requests = append(p.requests, session)
	p.mu.Unlock()
	postMessage.Call(p.window, focusSession, 0, 0)
}

func (p *panel) takeFocus() (attention.Session, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.requests) == 0 {
		return attention.Session{}, false
	}
	s := p.requests[0]
	p.requests = p.requests[1:]
	return s, true
}

type panelView struct {
	hwnd, instance                        uintptr
	setupButton, backButton, instructions uintptr
	choices                               [3]uintptr
	linkButtons, groupButtons             []uintptr
	visible                               []sessionGroupRow
	expanded                              map[[3]string]bool
	dismiss                               func([3]string)
	links                                 map[[3]string]linkedWindow
	model                                 dashboard
	selected                              [3]string
	hint                                  string
	page                                  int
	inSetup                               bool
	offset, width, height                 int
	scale                                 uint32
	fonts                                 panelFonts
}

const rowStart = 230
const rowHeight = 90

func (v *panelView) px(n int) uintptr { return uintptr(n * int(v.scale) / 96) }

func (v *panelView) target(s attention.Session) uintptr {
	if link, ok := v.links[s.Key()]; ok {
		if hwnd := liveWindow(link.ref); time.Since(link.used) <= 4*time.Hour && hwnd != 0 && windows.IsWindowVisible(windows.HWND(hwnd)) {
			return hwnd
		}
		delete(v.links, s.Key())
	}
	if s.Console != nil {
		if hwnd := terminalWindow(liveWindow(*s.Console)); hwnd != 0 {
			return hwnd
		}
	}
	if s.Parent != "" {
		if parent, ok := v.links[s.ParentKey()]; ok {
			return liveWindow(parent.ref)
		}
	}
	return 0
}

func (v *panelView) show() {
	showWindow.Call(v.hwnd, 9)
	user32.NewProc("SetForegroundWindow").Call(v.hwnd)
}

func (v *panelView) focus(s attention.Session) {
	v.selected = s.Key()
	v.inSetup = false
	v.hint = ""
	target := v.target(s)
	var desktopErr error
	if target != 0 {
		desktopErr = ensureWindowDesktop(target)
	}
	if target != 0 && desktopErr == nil && activateWindow(target) {
		if link, ok := v.links[s.Key()]; ok {
			link.used = time.Now()
			v.links[s.Key()] = link
		}
		invalidate.Call(v.hwnd, 0, 0)
		return
	}
	if target == 0 {
		v.hint = "Choose a window for " + s.Name() + "."
	} else if desktopErr != nil {
		v.hint = desktopErr.Error()
	} else {
		flashWindow(target)
		v.hint = "Windows kept the current window active. Check the flashing taskbar button."
	}
	// Reveal a selected subagent when its window needs attention in the dashboard.
	if v.expanded == nil {
		v.expanded = make(map[[3]string]bool)
	}
	ancestors := map[[3]string]bool{s.Key(): true}
	for parent := s.ParentKey(); parent[2] != "" && !ancestors[parent]; {
		ancestors[parent] = true
		v.expanded[parent] = true
		var next [3]string
		for _, row := range v.model.rows {
			if row.Key() == parent {
				next = row.ParentKey()
				break
			}
		}
		parent = next
	}
	v.visible = visibleSessionRows(v.model.rows, v.expanded)
	for i, row := range v.visible {
		if row.Key() == v.selected && (i < v.offset || i >= v.offset+v.visibleRows()) {
			v.offset = i
			break
		}
	}
	v.layout()
	if target == 0 || desktopErr != nil {
		v.show()
	}
}

func (v *panelView) visibleRows() int {
	return max(1, (v.height-rowStart-12)/rowHeight)
}

func (v *panelView) scroll(n int) {
	if v.inSetup {
		return
	}
	v.offset = min(max(0, n), max(0, len(v.visible)-v.visibleRows()))
	v.layout()
}

func (v *panelView) control(class, label string, style uintptr) uintptr {
	child, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(wide(class))),
		uintptr(unsafe.Pointer(wide(label))), 0x40000000|style, 0, 0, 0, 0, v.hwnd, 0, v.instance, 0)
	sendMessage.Call(child, 0x30, v.fonts.body, 1)
	return child
}

func (v *panelView) position(hwnd uintptr, visible bool, x, y, w, h int) {
	if !visible {
		showWindow.Call(hwnd, 0)
		return
	}
	moveWindow.Call(hwnd, v.px(x), v.px(y), v.px(max(1, w)), v.px(max(1, h)), 1)
	showWindow.Call(hwnd, 8) // SW_SHOWNA keeps control layout from taking focus.
}

type scrollInfo struct {
	size, mask      uint32
	min, max        int32
	page            uint32
	position, track int32
}

func (v *panelView) layout() {
	if v.setupButton == 0 || v.width <= 0 || v.height <= 0 {
		return
	}
	v.visible = visibleSessionRows(v.model.rows, v.expanded)
	count := v.visibleRows()
	v.offset = min(v.offset, max(0, len(v.visible)-count))
	v.position(v.setupButton, !v.inSetup, v.width-121, 27, 91, 36)
	v.position(v.backButton, v.inSetup, v.width-121, 27, 91, 36)
	for i, button := range v.choices {
		w := (v.width - 76) / 3
		v.position(button, v.inSetup, 30+i*(w+8), 102, w, 40)
	}
	v.position(v.instructions, v.inSetup, 30, 168, v.width-60, v.height-198)
	for len(v.linkButtons) < min(count, len(v.visible)) {
		button := v.control("BUTTON", "Actions", 0x1000b)
		group := v.control("BUTTON", "Subagents", 0x1000b)
		if button == 0 || group == 0 {
			break
		}
		v.linkButtons = append(v.linkButtons, button)
		v.groupButtons = append(v.groupButtons, group)
	}
	for i, button := range v.linkButtons {
		index := v.offset + i
		show := !v.inSetup && i < count && index < len(v.visible)
		group := show && v.visible[index].children != 0
		if group {
			row := v.visible[index]
			label := fmt.Sprintf("Show subagents (%d)", row.children)
			if v.expanded[row.Key()] {
				label = fmt.Sprintf("Hide subagents (%d)", row.children)
			}
			user32.NewProc("SetWindowTextW").Call(v.groupButtons[i], uintptr(unsafe.Pointer(wide(label))))
		}
		v.position(button, show, v.width-190, rowStart+i*rowHeight+10, 141, 30)
		v.position(v.groupButtons[i], group, v.width-190, rowStart+i*rowHeight+44, 141, 27)
	}
	n := len(v.visible)
	if v.inSetup {
		n = 0
	}
	info := scrollInfo{size: uint32(unsafe.Sizeof(scrollInfo{})), mask: 7, max: int32(max(0, n-1)),
		page: uint32(count), position: int32(v.offset)}
	user32.NewProc("SetScrollInfo").Call(v.hwnd, 1, uintptr(unsafe.Pointer(&info)), 1)
	invalidate.Call(v.hwnd, 0, 0)
}

func (v *panelView) click(button uintptr) {
	switch button {
	case v.setupButton:
		v.inSetup = true
		v.setup(0)
	case v.backButton:
		v.inSetup = false
		v.layout()
	default:
		for i, choice := range v.choices {
			if button == choice {
				v.setup(i)
				return
			}
		}
		if v.inSetup {
			return
		}
		for i, actions := range v.linkButtons {
			index := v.offset + i
			if index >= len(v.visible) {
				break
			}
			row := v.visible[index]
			switch button {
			case v.groupButtons[i]:
				v.expanded[row.Key()] = !v.expanded[row.Key()]
				v.layout()
				return
			case actions:
				v.sessionActions(row.Session, button)
				return
			}
		}
	}
}

func (v *panelView) sessionActions(row attention.Session, button uintptr) {
	menu, _, _ := user32.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return
	}
	defer user32.NewProc("DestroyMenu").Call(menu)
	label := "Choose window"
	if v.target(row) != 0 {
		label = "Change window"
		user32.NewProc("AppendMenuW").Call(menu, 0, 1, uintptr(unsafe.Pointer(wide("Go to window"))))
	}
	user32.NewProc("AppendMenuW").Call(menu, 0, 2, uintptr(unsafe.Pointer(wide(label))))
	user32.NewProc("AppendMenuW").Call(menu, 0, 3, uintptr(unsafe.Pointer(wide("Remove session"))))
	var rect windows.Rect
	user32.NewProc("GetWindowRect").Call(button, uintptr(unsafe.Pointer(&rect)))
	id, _, _ := user32.NewProc("TrackPopupMenu").Call(menu, 0x180, uintptr(rect.Left), uintptr(rect.Bottom), 0, v.hwnd, 0)
	switch id {
	case 1:
		v.focus(row)
	case 2:
		if ref, ok := chooseWindow(v.hwnd, button); ok && liveWindow(ref) != 0 {
			for _, current := range v.model.rows {
				if current.Key() == row.Key() {
					v.links[row.Key()] = linkedWindow{ref, time.Now()}
					v.selected, v.hint = row.Key(), ""
					v.layout()
					break
				}
			}
		}
	case 3:
		v.dismiss(row.Key())
	}
}

var setupDetails = []string{
	"Connect Claude Code\n\n1. In PowerShell, run .\\agentkey.exe install from the extracted agent-key folder. Select claude and choose Windows or your WSL distro.\n\n2. Restart Claude Code and send a prompt. Allow Claude Code's normal permission prompt to appear. A waiting session shows up here.\n\n3. If the session has no window yet, choose its terminal beside the session title.",
	"Connect OpenCode\n\n1. In PowerShell, run .\\agentkey.exe install from the extracted agent-key folder. Select opencode and choose Windows or your WSL distro.\n\n2. Restart OpenCode. Start a fresh session and ask it to run a command requiring approval. OpenCode 1.18.21 was used for this integration.\n\n3. Choose the hosting terminal beside the session title when a window has not been detected automatically.",
	"Connect another harness\n\nPublish one JSON event on stdin to the installed agentkey.exe. Use a stable lowercase harness name and session ID.\n\nPowerShell example\n'{\"session_id\":\"sample\",\"title\":\"Review build\",\"kind\":\"connect\"}' | & \"$env:LOCALAPPDATA\\AgentKey\\agentkey.exe\" event my-harness Windows\n\nSend connect, resume, finish, and disconnect for the session lifecycle. Use update for title changes. Send ask and reply with the same request_id for an approval or question. Optional fields include cwd, title and tool.\n\nIn WSL, invoke the same installed Windows executable through interop and use WSL/<distro> as the environment. Use Choose window to link the terminal.",
}

func (v *panelView) setup(page int) {
	v.page = page
	user32.NewProc("SetWindowTextW").Call(v.instructions, uintptr(unsafe.Pointer(wide(strings.ReplaceAll(setupDetails[page], "\n", "\r\n")))))
	v.layout()
}

func newPanel(toggleQuiet, quit func(), dismiss func([3]string)) (*panel, error) {
	p := &panel{done: make(chan struct{})}
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(p.done)
		user32.NewProc("SetProcessDPIAware").Call()
		v := panelView{links: make(map[[3]string]linkedWindow), scale: 96, expanded: make(map[[3]string]bool), dismiss: dismiss}
		var tray trayIcon
		taskbarCreated, _, _ := user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
		callback := syscall.NewCallback(func(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
			if taskbarCreated != 0 && uintptr(msg) == taskbarCreated {
				tray.present = false
				tray.refresh(hwnd, v.model, true)
				return 0
			}
			switch msg {
			case trayMessage:
				switch l & 0xffff {
				case 0x202, 0x400, 0x401: // WM_LBUTTONUP, NIN_SELECT, NIN_KEYSELECT
					p.open()
				case 0x205, 0x7b: // WM_RBUTTONUP, WM_CONTEXTMENU
					if !tray.version4 || l&0xffff == 0x7b {
						v.trayMenu(trayPoint{int32(int16(w)), int32(int16(w >> 16))}, tray.version4, toggleQuiet, quit)
					}
				}
				return 0
			case closePanel:
				tray.remove(hwnd)
				user32.NewProc("DestroyWindow").Call(hwnd)
				user32.NewProc("PostQuitMessage").Call(0)
				return 0
			case 0x10: // WM_CLOSE
				showWindow.Call(hwnd, 0)
				return 0
			case 0x14: // WM_ERASEBKGND
				return 1
			case 0x24: // WM_GETMINMAXINFO
				info := (*[5][2]int32)(unsafe.Pointer(l))
				info[3] = [2]int32{int32(v.px(540)), int32(v.px(515))}
			case 5: // WM_SIZE
				if w != 1 {
					v.width, v.height = int(l&0xffff)*96/int(v.scale), int(l>>16&0xffff)*96/int(v.scale)
					v.layout()
				}
				return 0
			case 0x0f: // WM_PAINT
				if v.hwnd != 0 {
					v.paint()
					return 0
				}
			case 0x2b: // WM_DRAWITEM
				v.drawButton((*drawItem)(unsafe.Pointer(l)))
				return 1
			case 0x138: // WM_CTLCOLORSTATIC, including our read-only instructions
				if l == v.instructions && v.instructions != 0 {
					setTextColor.Call(w, winColor(ink))
					gdi32.NewProc("SetBkColor").Call(w, winColor(surface))
					brush, _, _ := gdi32.NewProc("GetStockObject").Call(0) // WHITE_BRUSH
					return brush
				}
			case 0x111: // WM_COMMAND
				if w>>16 == 0 && l != 0 {
					v.click(l)
				}
				return 0
			case 0x20a: // WM_MOUSEWHEEL
				v.scroll(v.offset - int(int16(w>>16))/120)
				return 0
			case 0x115: // WM_VSCROLL
				switch w & 0xffff {
				case 0:
					v.scroll(v.offset - 1)
				case 1:
					v.scroll(v.offset + 1)
				case 2:
					v.scroll(v.offset - v.visibleRows())
				case 3:
					v.scroll(v.offset + v.visibleRows())
				case 4, 5:
					info := scrollInfo{size: uint32(unsafe.Sizeof(scrollInfo{})), mask: 0x10}
					user32.NewProc("GetScrollInfo").Call(hwnd, 1, uintptr(unsafe.Pointer(&info)))
					v.scroll(int(info.track))
				case 6:
					v.scroll(0)
				case 7:
					v.scroll(len(v.visible))
				}
				return 0
			case 0x113: // WM_TIMER
				tray.refresh(hwnd, v.model, false)
				if !v.inSetup && (v.model.state == attention.Disconnected || v.model.state == attention.Waiting || v.model.state == attention.Finished) {
					rect := v.rect(31, 94, 115, 180)
					invalidate.Call(hwnd, uintptr(unsafe.Pointer(&rect)), 0)
				}
				return 0
			case refreshPanel:
				p.mu.Lock()
				v.model = p.model
				p.mu.Unlock()
				tray.refresh(hwnd, v.model, false)
				active := make(map[[3]string]bool, len(v.model.rows))
				for _, row := range v.model.rows {
					active[row.Key()] = true
				}
				for key := range v.links {
					if !active[key] {
						delete(v.links, key)
						delete(v.expanded, key)
					}
				}
				var choices []windowChoice
				for _, row := range v.model.rows {
					if row.Parent != "" || row.Env == "Demo" || v.target(row) != 0 {
						continue
					}
					if choices == nil {
						choices = scanWindows()
					}
					if match, ok := uniqueWindow(row, choices, func(w windowChoice) (string, string) { return w.title, w.app }); ok {
						v.links[row.Key()] = linkedWindow{match.ref, time.Now()}
					}
				}
				v.layout()
				return 0
			case showPanel:
				v.inSetup, v.hint = false, ""
				v.layout()
				v.show()
				return 0
			case focusSession:
				if s, ok := p.takeFocus(); ok {
					v.focus(s)
				}
				return 0
			}
			ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), w, l)
			return ret
		})
		var instance windows.Handle
		if err := windows.GetModuleHandleEx(2, nil, &instance); err != nil {
			ready <- err
			return
		}
		v.instance = uintptr(instance)
		if proc := user32.NewProc("GetDpiForSystem"); proc.Find() == nil {
			if dpi, _, _ := proc.Call(); dpi > 0 {
				v.scale = uint32(dpi)
			}
		}
		cursor, _, _ := user32.NewProc("LoadCursorW").Call(0, 32512)
		class := windowClass{Proc: callback, Instance: v.instance, Cursor: cursor, Name: wide("AgentKeyDashboard")}
		atom, _, err := user32.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&class)))
		if atom == 0 {
			ready <- err
			return
		}
		hwnd, _, err := createWindow.Call(0, uintptr(atom), uintptr(unsafe.Pointer(wide("agent-key"))),
			0x00ef0000, 0x80000000, 0x80000000, v.px(760), v.px(658), 0, 0, v.instance, 0)
		if hwnd == 0 {
			ready <- err
			return
		}
		v.hwnd = hwnd
		v.fonts = v.makeFonts()
		v.setupButton = v.control("BUTTON", "Setup", 0x1000b)
		v.backButton = v.control("BUTTON", "Back", 0x1000b)
		for i, title := range []string{"Claude Code", "OpenCode", "Other harness"} {
			v.choices[i] = v.control("BUTTON", title, 0x1000b)
		}
		v.instructions = v.control("EDIT", "", 0x211844)
		sendMessage.Call(v.instructions, 0xd3, 3, v.px(15)|v.px(15)<<16) // EM_SETMARGINS
		if v.setupButton == 0 || v.backButton == 0 || v.instructions == 0 || v.choices[2] == 0 {
			ready <- fmt.Errorf("could not create agent-key controls")
			return
		}
		var bounds windows.Rect
		user32.NewProc("GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&bounds)))
		v.width, v.height = int(bounds.Right)*96/int(v.scale), int(bounds.Bottom)*96/int(v.scale)
		v.layout()
		user32.NewProc("SetTimer").Call(hwnd, 1, 120, 0)
		p.window = hwnd
		tray.refresh(hwnd, v.model, true)
		ready <- nil
		get := user32.NewProc("GetMessageW")
		translate := user32.NewProc("TranslateMessage")
		dispatch := user32.NewProc("DispatchMessageW")
		dialogKey := user32.NewProc("IsDialogMessageW")
		var m message
		for {
			result, _, _ := get.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(result) <= 0 {
				return
			}
			if m.ID >= 0x100 && m.ID <= 0x109 {
				if handled, _, _ := dialogKey.Call(hwnd, uintptr(unsafe.Pointer(&m))); handled != 0 {
					continue
				}
			}
			translate.Call(uintptr(unsafe.Pointer(&m)))
			dispatch.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	return p, <-ready
}
