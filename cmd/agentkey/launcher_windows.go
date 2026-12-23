package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shellLinkClass = mustCOMGUID("00021401-0000-0000-C000-000000000046")
	shellLinkIID   = mustCOMGUID("000214F9-0000-0000-C000-000000000046")
	persistFileIID = mustCOMGUID("0000010B-0000-0000-C000-000000000046")
)

func windowsLauncher(exe string, install bool) error {
	programs, err := windows.KnownFolderPath(windows.FOLDERID_Programs, 0)
	if err != nil {
		return err
	}
	// The dedicated link name keeps cleanup scoped to agent-key.
	dest := filepath.Join(programs, "agent-key.lnk")
	if !install {
		if err := os.Remove(dest); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(programs, 0700); err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := ole32.NewProc("CoInitializeEx").Call(0, 2)
	if int32(hr) >= 0 {
		defer ole32.NewProc("CoUninitialize").Call()
	} else if uint32(hr) != 0x80010106 {
		return fmt.Errorf("initialize shortcut support: HRESULT %08x", uint32(hr))
	}
	link := openDesktopCOMObject(&shellLinkClass, &shellLinkIID, 1)
	if link == nil {
		return errors.New("could not create a Windows shell shortcut")
	}
	defer link.release()
	ptr := uintptr(unsafe.Pointer(link))
	vtable := (*[21]uintptr)(unsafe.Pointer(link.vtable))
	for _, setting := range []struct {
		slot  int
		value string
	}{{7, "Open the agent-key dashboard"}, {11, "open"}, {20, exe}} {
		hr, _, _ = syscall.SyscallN(vtable[setting.slot], ptr, uintptr(unsafe.Pointer(wide(setting.value))))
		if int32(hr) < 0 {
			return fmt.Errorf("configure agent-key shortcut: HRESULT %08x", uint32(hr))
		}
	}
	var file *desktopCOMObject
	hr, _, _ = syscall.SyscallN(vtable[0], ptr, uintptr(unsafe.Pointer(&persistFileIID)), uintptr(unsafe.Pointer(&file)))
	if int32(hr) < 0 || file == nil {
		return fmt.Errorf("load shortcut writer: HRESULT %08x", uint32(hr))
	}
	defer file.release()
	hr, _, _ = syscall.SyscallN(file.vtable[6], uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(wide(dest))), 1)
	if int32(hr) < 0 {
		return fmt.Errorf("save agent-key shortcut: HRESULT %08x", uint32(hr))
	}
	return nil
}
