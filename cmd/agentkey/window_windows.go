package main

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"agentkey/internal/attention"
	"golang.org/x/sys/windows"
)

var kernel32 = windows.NewLazySystemDLL("kernel32.dll")
var getAncestor = user32.NewProc("GetAncestor")

// Remember process creation time too. A window handle or PID on its own can
// refer to a different application by the time the engineer presses the key.
func windowIdentity(hwnd uintptr) (attention.WindowRef, bool) {
	var pid uint32
	if hwnd == 0 {
		return attention.WindowRef{}, false
	}
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid); err != nil {
		return attention.WindowRef{}, false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return attention.WindowRef{}, false
	}
	defer windows.CloseHandle(h)
	var created, exit, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exit, &kernel, &user) != nil {
		return attention.WindowRef{}, false
	}
	return attention.WindowRef{Handle: uint64(hwnd), PID: pid, Created: uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime)}, true
}

func liveWindow(ref attention.WindowRef) uintptr {
	hwnd := uintptr(ref.Handle)
	observed, ok := windowIdentity(hwnd)
	if !ok || observed != ref {
		return 0
	}
	return hwnd
}

func className(hwnd uintptr) string {
	var name [256]uint16
	n, _ := windows.GetClassName(windows.HWND(hwnd), &name[0], int32(len(name)))
	if n <= 0 {
		return ""
	}
	return windows.UTF16ToString(name[:n])
}

func terminalWindow(console uintptr) uintptr {
	if console == 0 {
		return 0
	}
	// Modern Windows Terminal owns the invisible pseudoconsole window.
	// Resolve the current owner again on press in case the tab has moved.
	root, _, _ := getAncestor.Call(console, 3) // GA_ROOTOWNER
	if !windows.IsWindowVisible(windows.HWND(root)) {
		return 0
	}
	// If GetConsoleWindow itself is visible, it is the actual console UI.
	if root == console || className(root) == "CASCADIA_HOSTING_WINDOW_CLASS" {
		return root
	}
	return 0
}

func callerConsole() *attention.WindowRef {
	getConsole := kernel32.NewProc("GetConsoleWindow")
	capture := func() *attention.WindowRef {
		hwnd, _, _ := getConsole.Call()
		if terminalWindow(hwnd) == 0 {
			return nil
		}
		ref, ok := windowIdentity(hwnd)
		if !ok {
			return nil
		}
		return &ref
	}
	// A newly spawned forwarder can have a temporary console of its own.
	// Only use an inherited console if another process is attached to it.
	var pids [2]uint32
	count, _, _ := kernel32.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	if count > 1 {
		if ref := capture(); ref != nil {
			return ref
		}
	}
	// Native agents sometimes hide/detach their child forwarder. Its direct
	// parent can still have the CLI's console, even with stdin redirected.
	kernel32.NewProc("FreeConsole").Call()
	attached, _, _ := kernel32.NewProc("AttachConsole").Call(0xffffffff) // ATTACH_PARENT_PROCESS
	if attached == 0 {
		return nil
	}
	return capture()
}

func windowHasKeyboardFocus(hwnd uintptr) bool {
	foreground := uintptr(windows.GetForegroundWindow())
	if foreground == 0 {
		return false
	}
	root, _, _ := getAncestor.Call(foreground, 3)
	if foreground != hwnd && root != hwnd {
		return false
	}
	info := struct {
		size, flags                                        uint32
		active, focus, capture, menuOwner, moveSize, caret uintptr
		rect                                               windows.Rect
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, _ := user32.NewProc("GetGUIThreadInfo").Call(0, uintptr(unsafe.Pointer(&info)))
	if ok == 0 || info.focus == 0 {
		return false
	}
	focusRoot, _, _ := getAncestor.Call(info.focus, 3)
	return info.focus == hwnd || focusRoot == hwnd
}

func activateWindow(hwnd uintptr) bool {
	if hwnd == 0 || !windows.IsWindowVisible(windows.HWND(hwnd)) {
		return false
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	targetThread, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), nil)
	if err != nil {
		return false
	}
	thread := windows.GetCurrentThreadId()
	minimized, _, _ := user32.NewProc("IsIconic").Call(hwnd)
	if minimized != 0 {
		if targetThread == thread {
			showWindow.Call(hwnd, 9) // SW_RESTORE
		} else {
			user32.NewProc("ShowWindowAsync").Call(hwnd, 9)
		}
	}
	foreground := user32.NewProc("SetForegroundWindow")
	tryFocus := func() bool {
		foreground.Call(hwnd)
		for range 8 {
			if windowHasKeyboardFocus(hwnd) {
				return true
			}
			time.Sleep(15 * time.Millisecond)
		}
		return windowHasKeyboardFocus(hwnd)
	}
	if tryFocus() {
		return true
	}
	// The HID event arrives on a background thread. Temporarily join the
	// foreground queue so Windows can activate the window during this press.
	activeThread, err := windows.GetWindowThreadProcessId(windows.GetForegroundWindow(), nil)
	if err != nil || activeThread == thread {
		return false
	}
	attach := user32.NewProc("AttachThreadInput")
	ok, _, _ := attach.Call(uintptr(thread), uintptr(activeThread), 1)
	if ok == 0 {
		return false
	}
	tryFocus()
	attach.Call(uintptr(thread), uintptr(activeThread), 0)
	return windowHasKeyboardFocus(hwnd)
}

type windowChoice struct {
	title string
	app   string
	ref   attention.WindowRef
}

// The callback is allocated once. EnumWindows runs it synchronously.
var enumerateChoice = syscall.NewCallback(func(hwnd uintptr, choices *[]windowChoice) uintptr {
	if !windows.IsWindowVisible(windows.HWND(hwnd)) {
		return 1
	}
	root, _, _ := getAncestor.Call(hwnd, 3)
	if root != hwnd || hwnd == uintptr(windows.GetShellWindow()) {
		return 1
	}
	var title [512]uint16
	n, _, _ := user32.NewProc("GetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	if n == 0 {
		return 1
	}
	ref, ok := windowIdentity(hwnd)
	if ok && ref.PID != uint32(os.Getpid()) {
		*choices = append(*choices, windowChoice{windows.UTF16ToString(title[:n]), className(hwnd), ref})
	}
	return 1
})

// Pop up a user-initiated picker for terminals and IDEs with no console owner.
// Titles are labels only. The selected item's validated handle identifies it.
func scanWindows() []windowChoice {
	var choices []windowChoice
	if err := windows.EnumWindows(enumerateChoice, unsafe.Pointer(&choices)); err != nil {
		return nil
	}
	return choices
}

func chooseWindow(owner, button uintptr) (attention.WindowRef, bool) {
	choices := scanWindows()
	if len(choices) == 0 {
		return attention.WindowRef{}, false
	}
	sort.Slice(choices, func(i, j int) bool { return choices[i].title < choices[j].title })
	menu, _, _ := user32.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return attention.WindowRef{}, false
	}
	defer user32.NewProc("DestroyMenu").Call(menu)
	count := make(map[string]int, len(choices))
	for _, w := range choices {
		count[w.title]++
	}
	for i, w := range choices {
		label := strings.ReplaceAll(w.title, "&", "&&")
		if count[w.title] > 1 {
			label += fmt.Sprintf("  (window %d)", i+1)
		}
		user32.NewProc("AppendMenuW").Call(menu, 0, uintptr(i+1), uintptr(unsafe.Pointer(wide(label))))
	}
	var rect windows.Rect
	user32.NewProc("GetWindowRect").Call(button, uintptr(unsafe.Pointer(&rect)))
	id, _, _ := user32.NewProc("TrackPopupMenu").Call(menu, 0x100|0x80, uintptr(rect.Left), uintptr(rect.Bottom), 0, owner, 0)
	if id == 0 || id > uintptr(len(choices)) {
		return attention.WindowRef{}, false
	}
	return choices[id-1].ref, true
}
