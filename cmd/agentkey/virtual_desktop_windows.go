package main

import (
	"errors"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32                     = windows.NewLazySystemDLL("ole32.dll")
	createCOMInstance         = ole32.NewProc("CoCreateInstance")
	virtualDesktopManager     = mustCOMGUID("AA509086-5CA9-4C25-8F95-589D3C07B48A")
	virtualDesktopManagerIID  = mustCOMGUID("A5CD92FF-29BE-454C-8D04-D82879FB3F1B")
	immersiveShell            = mustCOMGUID("C2F03A33-21F5-47FA-B4BB-156362A2F239")
	serviceProviderIID        = mustCOMGUID("6D5140C1-7436-11CE-8034-00AA006009FA")
	virtualDesktopService     = mustCOMGUID("C5E0CDCA-7B6E-41B2-9FC4-D93975CC467B")
	virtualDesktopInternalIID = mustCOMGUID("53F5CA0B-158F-4124-900C-057158060B27")
	virtualDesktopIID         = mustCOMGUID("3F07F4BE-B107-441A-AF0F-39D82529072C")
)

var errOtherVirtualDesktop = errors.New("This window is on another virtual desktop. Use Win+Tab to switch to it.")

func mustCOMGUID(s string) windows.GUID {
	guid, err := windows.GUIDFromString("{" + s + "}")
	if err != nil {
		panic(err)
	}
	return guid
}

type desktopCOMObject struct {
	vtable *[10]uintptr
}

func (obj *desktopCOMObject) release() {
	syscall.SyscallN(obj.vtable[2], uintptr(unsafe.Pointer(obj)))
}

func openDesktopCOMObject(class, iid *windows.GUID, context uintptr) *desktopCOMObject {
	var obj *desktopCOMObject
	result, _, _ := createCOMInstance.Call(uintptr(unsafe.Pointer(class)), 0, context,
		uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&obj)))
	if int32(result) < 0 {
		return nil
	}
	return obj
}

func (obj *desktopCOMObject) onCurrentDesktop(hwnd uintptr) (bool, bool) {
	var current int32
	result, _, _ := syscall.SyscallN(obj.vtable[3], uintptr(unsafe.Pointer(obj)), hwnd, uintptr(unsafe.Pointer(&current)))
	return current != 0, int32(result) >= 0
}

func supportsDesktopSwitch(build uint32) bool {
	// The interface below has this layout on Windows 11 24H2 and 25H2.
	// An unrecognized build uses only the documented Windows interface.
	return build == 26100 || build == 26200
}

// ensureWindowDesktop is called on the panel thread before setting focus.
// A failed public query leaves ordinary window activation available.
func ensureWindowDesktop(hwnd uintptr) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := ole32.NewProc("CoInitializeEx").Call(0, 2) // COINIT_APARTMENTTHREADED
	if int32(hr) >= 0 {
		defer ole32.NewProc("CoUninitialize").Call()
	} else if uint32(hr) != 0x80010106 { // RPC_E_CHANGED_MODE means COM is already initialized.
		return nil
	}
	manager := openDesktopCOMObject(&virtualDesktopManager, &virtualDesktopManagerIID, 1)
	if manager == nil {
		return nil
	}
	defer manager.release()
	if current, ok := manager.onCurrentDesktop(hwnd); current || !ok {
		return nil
	}
	if !supportsDesktopSwitch(windows.RtlGetVersion().BuildNumber) {
		return errOtherVirtualDesktop
	}

	var id windows.GUID
	result, _, _ := syscall.SyscallN(manager.vtable[4], uintptr(unsafe.Pointer(manager)), hwnd, uintptr(unsafe.Pointer(&id)))
	if int32(result) < 0 || id == (windows.GUID{}) || !switchToVirtualDesktop(&id) {
		return errOtherVirtualDesktop
	}
	deadline := time.Now().Add(300 * time.Millisecond)
	for {
		if current, ok := manager.onCurrentDesktop(hwnd); current && ok {
			return nil
		}
		if time.Now().After(deadline) {
			return errOtherVirtualDesktop
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func switchToVirtualDesktop(id *windows.GUID) bool {
	// Verified interface IDs and slots for the targeted Windows builds:
	// https://github.com/MScholtes/VirtualDesktop/blob/master/VirtualDesktop11-24H2.cs
	// https://github.com/ramensoftware/windhawk-mods/blob/main/mods/virtual-desktop-helper.wh.cpp
	shell := openDesktopCOMObject(&immersiveShell, &serviceProviderIID, 4)
	if shell == nil {
		return false
	}
	defer shell.release()
	var internal *desktopCOMObject
	result, _, _ := syscall.SyscallN(shell.vtable[3], uintptr(unsafe.Pointer(shell)),
		uintptr(unsafe.Pointer(&virtualDesktopService)), uintptr(unsafe.Pointer(&virtualDesktopInternalIID)),
		uintptr(unsafe.Pointer(&internal)))
	if int32(result) < 0 || internal == nil {
		return false
	}
	defer internal.release()

	var desktops *desktopCOMObject
	result, _, _ = syscall.SyscallN(internal.vtable[7], uintptr(unsafe.Pointer(internal)), uintptr(unsafe.Pointer(&desktops)))
	if int32(result) < 0 || desktops == nil {
		return false
	}
	defer desktops.release()
	var count uint32
	result, _, _ = syscall.SyscallN(desktops.vtable[3], uintptr(unsafe.Pointer(desktops)), uintptr(unsafe.Pointer(&count)))
	if int32(result) < 0 {
		return false
	}
	for i := uint32(0); i < count; i++ {
		var desktop *desktopCOMObject
		result, _, _ = syscall.SyscallN(desktops.vtable[4], uintptr(unsafe.Pointer(desktops)), uintptr(i),
			uintptr(unsafe.Pointer(&virtualDesktopIID)), uintptr(unsafe.Pointer(&desktop)))
		if int32(result) < 0 || desktop == nil {
			continue
		}
		var candidate windows.GUID
		result, _, _ = syscall.SyscallN(desktop.vtable[4], uintptr(unsafe.Pointer(desktop)), uintptr(unsafe.Pointer(&candidate)))
		if int32(result) >= 0 && candidate == *id {
			result, _, _ = syscall.SyscallN(internal.vtable[9], uintptr(unsafe.Pointer(internal)), uintptr(unsafe.Pointer(desktop)))
			desktop.release()
			return int32(result) >= 0
		}
		desktop.release()
	}
	return false
}
