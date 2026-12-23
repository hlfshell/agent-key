package main

import (
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

type panelFonts struct{ title, heading, body, small, button uintptr }

func (v *panelView) makeFonts() panelFonts {
	font := func(size, weight int) uintptr {
		h, _, _ := gdi32.NewProc("CreateFontW").Call(-v.px(size), 0, 0, 0, uintptr(weight),
			0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Segoe UI"))))
		return h
	}
	return panelFonts{font(33, 700), font(22, 650), font(15, 400), font(13, 400), font(14, 600)}
}

func (v *panelView) rect(x, y, w, h int) windows.Rect {
	return windows.Rect{Left: int32(v.px(x)), Top: int32(v.px(y)), Right: int32(v.px(x + w)), Bottom: int32(v.px(y + h))}
}

func winColor(rgb uint32) uintptr { return uintptr(rgb>>16 | rgb&0xff00 | (rgb&0xff)<<16) }

func mixColor(a, b uint32, amount float64) uint32 {
	var result uint32
	for _, shift := range []uint{0, 8, 16} {
		first, second := float64(a>>shift&255), float64(b>>shift&255)
		result |= uint32(first+(second-first)*amount) << shift
	}
	return result
}

var selectObject = gdi32.NewProc("SelectObject")
var deleteObject = gdi32.NewProc("DeleteObject")
var makeBrush = gdi32.NewProc("CreateSolidBrush")
var fillRect = user32.NewProc("FillRect")
var roundRect = gdi32.NewProc("RoundRect")
var setTextColor = gdi32.NewProc("SetTextColor")
var setBkMode = gdi32.NewProc("SetBkMode")
var drawText = user32.NewProc("DrawTextW")

func fill(dc uintptr, r windows.Rect, color uint32) {
	brush, _, _ := makeBrush.Call(winColor(color))
	fillRect.Call(dc, uintptr(unsafe.Pointer(&r)), brush)
	deleteObject.Call(brush)
}

func rounded(dc uintptr, r windows.Rect, radius uintptr, color uint32) {
	brush, _, _ := makeBrush.Call(winColor(color))
	pen, _, _ := gdi32.NewProc("GetStockObject").Call(8) // NULL_PEN
	previousBrush, _, _ := selectObject.Call(dc, brush)
	previousPen, _, _ := selectObject.Call(dc, pen)
	roundRect.Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), radius, radius)
	selectObject.Call(dc, previousPen)
	selectObject.Call(dc, previousBrush)
	deleteObject.Call(brush)
}

func textLine(dc uintptr, r windows.Rect, font uintptr, color uint32, text string, center bool) {
	old, _, _ := selectObject.Call(dc, font)
	setTextColor.Call(dc, winColor(color))
	setBkMode.Call(dc, 1)
	flags := uintptr(0x20 | 0x4 | 0x800 | 0x8000) // single line, centered vertically, literal ampersands, ellipsis
	if center {
		flags |= 1
	}
	drawText.Call(dc, uintptr(unsafe.Pointer(wide(text))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags)
	selectObject.Call(dc, old)
}

type drawItem struct {
	controlType, controlID, itemID, action, state uint32
	window, dc                                    uintptr
	rect                                          windows.Rect
	itemData                                      uintptr
}

func (v *panelView) drawButton(i *drawItem) {
	color, foreground := uint32(buttonBackground), uint32(buttonInk)
	active := i.window == v.setupButton || v.inSetup && i.window == v.choices[v.page]
	if active {
		color, foreground = accent, surface
	}
	if i.state&1 != 0 {
		color = mixColor(color, ink, .18)
	}
	if i.state&0x10 != 0 {
		rounded(i.dc, i.rect, v.px(11), focusRing)
		i.rect.Left += 2
		i.rect.Right -= 2
		i.rect.Top += 2
		i.rect.Bottom -= 2
	}
	rounded(i.dc, i.rect, v.px(11), color)
	var label [128]uint16
	user32.NewProc("GetWindowTextW").Call(i.window, uintptr(unsafe.Pointer(&label[0])), uintptr(len(label)))
	textLine(i.dc, i.rect, v.fonts.button, foreground, windows.UTF16ToString(label[:]), true)
}

type paintStruct struct {
	dc              uintptr
	erase           uint32
	rect            windows.Rect
	restore, update uint32
	reserved        [32]byte
}

func (v *panelView) paint() {
	var ps paintStruct
	dc, _, _ := user32.NewProc("BeginPaint").Call(v.hwnd, uintptr(unsafe.Pointer(&ps)))
	defer user32.NewProc("EndPaint").Call(v.hwnd, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 {
		return
	}
	buffer, _, _ := gdi32.NewProc("CreateCompatibleDC").Call(dc)
	if buffer == 0 {
		v.draw(dc)
		return
	}
	defer gdi32.NewProc("DeleteDC").Call(buffer)
	bitmap, _, _ := gdi32.NewProc("CreateCompatibleBitmap").Call(dc, v.px(v.width), v.px(v.height))
	if bitmap == 0 {
		v.draw(dc)
		return
	}
	defer deleteObject.Call(bitmap)
	prior, _, _ := selectObject.Call(buffer, bitmap)
	defer selectObject.Call(buffer, prior)
	v.draw(buffer)
	r := ps.rect
	gdi32.NewProc("BitBlt").Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top),
		buffer, uintptr(r.Left), uintptr(r.Top), 0xcc0020)
}

func (v *panelView) draw(dc uintptr) {
	fill(dc, v.rect(0, 0, v.width, v.height), background)
	write := func(x, y, w, h int, font uintptr, color uint32, label string) {
		textLine(dc, v.rect(x, y, w, h), font, color, label, false)
	}
	write(30, 20, v.width-166, 48, v.fonts.title, ink, "agent-key")
	if v.inSetup {
		write(31, 67, v.width-62, 25, v.fonts.body, muted, "Connect your coding tools")
		rounded(dc, v.rect(22, 154, v.width-44, v.height-176), v.px(18), surface)
		return
	}
	color, intensity := statusLight(v.model.state)
	rounded(dc, v.rect(30, 86, v.width-60, 100), v.px(19), surface)
	for _, ring := range []struct {
		size  int
		shade float64
	}{{70, .14}, {54, .30}, {37, .74}, {23, 1}} {
		r := v.rect(78-ring.size/2, 136-ring.size/2, ring.size, ring.size)
		rounded(dc, r, v.px(ring.size), mixColor(surface, color, ring.shade*intensity))
	}
	write(128, 105, v.width-176, 32, v.fonts.heading, ink, v.model.state.Label())
	board := v.model.board
	if strings.HasPrefix(board, "Waiting for NeoKey") {
		board = "Waiting for your NeoKey"
	}
	write(129, 140, v.width-179, 24, v.fonts.body, muted, board)
	n := len(v.model.rows)
	label := fmt.Sprintf("Sessions  ·  %d", n)
	write(31, 195, 175, 25, v.fonts.body, ink, label)
	if v.hint != "" {
		write(205, 195, v.width-235, 25, v.fonts.small, muted, v.hint)
	}
	n = len(v.visible)
	if n == 0 {
		rounded(dc, v.rect(30, rowStart, v.width-60, 107), v.px(16), surface)
		write(49, rowStart+16, v.width-98, 29, v.fonts.heading, ink, "No sessions yet")
		write(50, rowStart+53, v.width-98, 26, v.fonts.body, muted, "Open Setup to connect an agent, then start a session.")
		return
	}
	for i := 0; i < v.visibleRows() && v.offset+i < n; i++ {
		row := v.visible[v.offset+i]
		indent := min(row.depth, 4) * 10
		y := rowStart + i*rowHeight
		card := uint32(surface)
		if row.Key() == v.selected {
			card = selectedSurface
		}
		rounded(dc, v.rect(30, y, v.width-60, 80), v.px(16), card)
		dot, _ := statusLight(row.State)
		rounded(dc, v.rect(48+indent, y+22, 9, 9), v.px(9), dot)
		write(66+indent, y+11, v.width-280-indent, 28, v.fonts.body, ink, row.Name())
		detail := row.AgentName() + "  ·  " + row.Env + "  ·  " + row.State.Label()
		write(66+indent, y+42, v.width-280-indent, 23, v.fonts.small, muted, detail)
		if target := v.target(row.Session); target != 0 && row.children == 0 {
			var title [512]uint16
			user32.NewProc("GetWindowTextW").Call(target, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
			textLine(dc, v.rect(v.width-173, y+54, 124, 18), v.fonts.small, muted, windows.UTF16ToString(title[:]), true)
		}
	}
}

func flashWindow(hwnd uintptr) {
	type flashInfo struct {
		size                  uint32
		window                uintptr
		flags, count, timeout uint32
	}
	info := flashInfo{window: hwnd, flags: 2, count: 3}
	info.size = uint32(unsafe.Sizeof(info))
	user32.NewProc("FlashWindowEx").Call(uintptr(unsafe.Pointer(&info)))
}
