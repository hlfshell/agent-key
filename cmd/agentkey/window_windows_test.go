package main

import (
	"runtime"
	"testing"
	"time"
	"unsafe"

	"agentkey/internal/attention"
	"golang.org/x/sys/windows"
)

// Exercise real HWND ownership, restoration and selection on a Windows desktop.
// Both host windows deliberately have the same title.
func TestFocusSelectedWindow(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(2, nil, &instance); err != nil {
		t.Fatal(err)
	}
	class := windowClass{Proc: defWindowProc.Addr(), Instance: uintptr(instance), Name: wide("CASCADIA_HOSTING_WINDOW_CLASS")}
	atom, _, err := user32.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&class)))
	if atom == 0 {
		t.Fatal(err)
	}
	defer user32.NewProc("UnregisterClassW").Call(atom, uintptr(instance))
	create := func(class, style, owner uintptr) uintptr {
		t.Helper()
		hw, _, err := createWindow.Call(0, class, uintptr(unsafe.Pointer(wide("robot-sim"))), style, 40, 40, 400, 180, owner, 0, uintptr(instance), 0)
		if hw == 0 {
			t.Fatal(err)
		}
		return hw
	}
	destroy := user32.NewProc("DestroyWindow")
	first := create(atom, 0x10cf0000, 0)
	defer destroy.Call(first)
	second := create(atom, 0x10cf0000, 0)
	defer destroy.Call(second)
	anchor := create(uintptr(unsafe.Pointer(wide("STATIC"))), 0x80000000, first)
	defer destroy.Call(anchor)
	ref, ok := windowIdentity(anchor)
	if !ok {
		t.Fatal("missing console identity")
	}
	v := panelView{links: make(map[[3]string]linkedWindow)}
	session := attention.Session{Event: attention.Event{Agent: "claude", Env: "Windows", Session: "s", Console: &ref}}
	if v.target(session) != first {
		t.Fatal("did not resolve the console owner")
	}
	if err := ensureWindowDesktop(first); err != nil {
		t.Fatalf("same-desktop activation failed: %v", err)
	}
	showWindow.Call(first, 6) // SW_MINIMIZE
	if !activateWindow(second) || !activateWindow(v.target(session)) {
		t.Fatal("could not raise the selected window")
	}
	// ShowWindowAsync posts the restore to the target's thread.
	var m message
	for {
		ret, _, _ := user32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1)
		if ret == 0 {
			break
		}
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
	}
	iconic, _, _ := user32.NewProc("IsIconic").Call(first)
	if iconic != 0 || uintptr(windows.GetForegroundWindow()) != first {
		t.Fatal("selected window was not restored to foreground")
	}

	// A stale identity must not focus the HWND, even if the title matches.
	ref.Created++
	if v.target(session) != 0 {
		t.Fatal("accepted stale console identity")
	}
	chosen, ok := windowIdentity(second)
	if !ok {
		t.Fatal("missing chosen window identity")
	}
	v.links[session.Key()] = linkedWindow{ref: chosen, used: time.Now().Add(-5 * time.Hour)}
	if v.target(session) != 0 {
		t.Fatal("expired manual binding was used")
	}
	v.links[session.Key()] = linkedWindow{ref: chosen, used: time.Now()}
	if v.target(session) != second {
		t.Fatal("manual binding was not used")
	}
	session.Env = "WSL/Ubuntu"
	if v.target(session) != 0 {
		t.Fatal("manual binding leaked across environments")
	}
	session.Env = "Windows"
	showWindow.Call(second, 0)
	if v.target(session) != 0 {
		t.Fatal("hidden window remained a target")
	}
}

func TestDesktopSwitchBuilds(t *testing.T) {
	for _, build := range []uint32{19045, 22631, 26099, 26100, 26101, 26200, 26201, 28000} {
		want := build == 26100 || build == 26200
		if got := supportsDesktopSwitch(build); got != want {
			t.Errorf("build %d: got %v, want %v", build, got, want)
		}
	}
}
