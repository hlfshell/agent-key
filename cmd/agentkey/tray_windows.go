package main

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var notifyIcon = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")

const (
	trayMessage = 0x8004
	trayID      = 1
)

type notifyIconData struct {
	size           uint32
	window         uintptr
	id, flags, msg uint32
	icon           uintptr
	tip            [128]uint16
	state, mask    uint32
	info           [256]uint16
	version        uint32
	title          [64]uint16
	infoFlags      uint32
	guid           windows.GUID
	balloonIcon    uintptr
}

type trayIcon struct {
	present, version4 bool
	color             uint32
	tip               string
	retryTicks        int
}

func (t *trayIcon) refresh(hwnd uintptr, model dashboard, force bool) {
	if !t.present && !force && t.retryTicks > 0 {
		t.retryTicks--
		return
	}
	color, power := statusLight(model.state)
	if model.quiet {
		power = 0
	}
	// Quantize the pulse to avoid replacing the taskbar icon for tiny changes.
	power = float64(int(power*8+.5)) / 8
	color = mixColor(0x202631, color, power)
	tip := "agent-key · " + model.state.Label()
	if model.quiet {
		tip += " · Do not disturb"
	}
	if t.present && !force && color == t.color && tip == t.tip {
		return
	}
	icon := makeTrayIcon(color)
	if icon == 0 {
		t.retryTicks = 8
		return
	}
	defer user32.NewProc("DestroyIcon").Call(icon)
	data := notifyIconData{size: uint32(unsafe.Sizeof(notifyIconData{})), window: hwnd, id: trayID,
		flags: 0x87, msg: trayMessage, icon: icon} // NIF_MESSAGE | NIF_ICON | NIF_TIP | NIF_SHOWTIP
	copy(data.tip[:len(data.tip)-1], windows.StringToUTF16(tip))
	action := uintptr(0) // NIM_ADD
	if t.present {
		action = 1 // NIM_MODIFY
	}
	result, _, _ := notifyIcon.Call(action, uintptr(unsafe.Pointer(&data)))
	if result == 0 {
		t.present = false
		t.retryTicks = 8
		return
	}
	t.present, t.color, t.tip = true, color, tip
	if action == 0 {
		t.version4 = false
		data.version = 4
		result, _, _ = notifyIcon.Call(4, uintptr(unsafe.Pointer(&data))) // NIM_SETVERSION
		t.version4 = result != 0
	}
}

func (t *trayIcon) remove(hwnd uintptr) {
	if !t.present {
		return
	}
	data := notifyIconData{size: uint32(unsafe.Sizeof(notifyIconData{})), window: hwnd, id: trayID}
	notifyIcon.Call(2, uintptr(unsafe.Pointer(&data))) // NIM_DELETE
	t.present = false
}

type trayBitmapInfo struct {
	size          uint32
	width, height int32
	planes, depth uint16
	rest          [6]uint32
}

type trayIconInfo struct {
	icon, x, y  uint32
	mask, color uintptr
}

func makeTrayIcon(color uint32) uintptr {
	const size = 32
	bmi := trayBitmapInfo{size: uint32(unsafe.Sizeof(trayBitmapInfo{})), width: size, height: -size, planes: 1, depth: 32}
	var bits *[size * size]uint32
	bitmap, _, _ := gdi32.NewProc("CreateDIBSection").Call(0, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 {
		return 0
	}
	defer gdi32.NewProc("DeleteObject").Call(bitmap)
	if bits == nil {
		return 0
	}
	var maskBits [size * size / 8]byte
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			index := y*size + x
			dx, dy := max(0, max(8-x, x-23)), max(0, max(8-y, y-23))
			switch {
			case dx*dx+dy*dy > 25:
				bits[index] = 0
				maskBits[index/8] |= 1 << (7 - index%8)
			case (x-16)*(x-16)+(y-16)*(y-16) <= 40:
				bits[index] = 0xff000000 | color
			case dx*dx+dy*dy > 12 || x == 3 || x == 28 || y == 3 || y == 28:
				bits[index] = 0xff8290a4
			default:
				bits[index] = 0xff111318
			}
		}
	}
	mask, _, _ := gdi32.NewProc("CreateBitmap").Call(size, size, 1, 1, uintptr(unsafe.Pointer(&maskBits[0])))
	if mask == 0 {
		return 0
	}
	defer gdi32.NewProc("DeleteObject").Call(mask)
	info := trayIconInfo{icon: 1, mask: mask, color: bitmap}
	icon, _, _ := user32.NewProc("CreateIconIndirect").Call(uintptr(unsafe.Pointer(&info)))
	return icon
}

type trayPoint struct{ x, y int32 }

func (v *panelView) trayMenu(anchor trayPoint, anchored bool, toggleQuiet, quit func()) {
	menu, _, _ := user32.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return
	}
	defer user32.NewProc("DestroyMenu").Call(menu)
	appendItem := func(flags, id uintptr, label string) {
		user32.NewProc("AppendMenuW").Call(menu, flags, id, uintptr(unsafe.Pointer(wide(strings.ReplaceAll(label, "&", "&&")))))
	}
	const (
		openDashboard = 1
		quiet         = 2
		exit          = 3
		firstSession  = 10
	)
	appendItem(1, 0, v.model.state.Label()) // MF_GRAYED
	appendItem(0, openDashboard, "Open dashboard")
	rows := v.model.rows[:min(len(v.model.rows), 12)]
	if len(rows) > 0 {
		appendItem(0x800, 0, "")
		for i, row := range rows {
			appendItem(0, uintptr(firstSession+i), row.Name()+" · "+row.AgentName()+" · "+row.AlertLabel())
		}
	}
	appendItem(0x800, 0, "")
	var checked uintptr
	if v.model.quiet {
		checked = 0x8 // MF_CHECKED
	}
	appendItem(checked, quiet, "Do not disturb")
	appendItem(0, exit, "Quit agent-key")

	if !anchored {
		user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&anchor)))
	}
	user32.NewProc("SetForegroundWindow").Call(v.hwnd)
	id, _, _ := user32.NewProc("TrackPopupMenu").Call(menu, 0x182, uintptr(anchor.x), uintptr(anchor.y), 0, v.hwnd, 0)
	postMessage.Call(v.hwnd, 0, 0, 0) // WM_NULL lets the next menu close normally.
	switch {
	case id == openDashboard:
		postMessage.Call(v.hwnd, showPanel, 0, 0)
	case id == quiet:
		toggleQuiet()
	case id == exit:
		quit()
	case id >= firstSession && int(id-firstSession) < len(rows):
		key := rows[id-firstSession].Key()
		for _, row := range v.model.rows {
			if row.Key() == key {
				v.focus(row)
				break
			}
		}
	}
}
