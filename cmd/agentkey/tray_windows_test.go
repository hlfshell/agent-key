package main

import (
	"agentkey/internal/attention"
	"agentkey/internal/lights"
	"testing"
	"unsafe"
)

func TestTrayIcon(t *testing.T) {
	if size := unsafe.Sizeof(notifyIconData{}); size != 976 {
		t.Fatalf("NOTIFYICONDATAW is %d bytes, expected 976 on 64-bit Windows", size)
	}
	icon := makeTrayIcon(0x3e63dd)
	if icon == 0 {
		t.Fatal("could not create the notification icon")
	}
	if ok, _, err := user32.NewProc("DestroyIcon").Call(icon); ok == 0 {
		t.Fatalf("could not release the notification icon: %v", err)
	}
}

func TestTrayDoNotDisturb(t *testing.T) {
	s := &service{lights: lights.Defaults(), state: attention.Waiting}
	active := s.RGB()
	s.toggleQuiet()
	if s.RGB() == active {
		t.Fatal("do not disturb did not change the LED frame")
	}
	s.toggleQuiet()
	if s.RGB() != active {
		t.Fatal("disabling do not disturb did not restore the LED frame")
	}
}
