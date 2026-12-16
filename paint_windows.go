package main

import (
	"syscall"
	"unsafe"
)

var copyDrawItem = syscall.NewLazyDLL("kernel32.dll").NewProc("RtlMoveMemory")

// Win32 使用 COLORREF（低字节为红）。只创建一份字体与画刷供窗口复用。
var (
	gdi                    = syscall.NewLazyDLL("gdi32.dll")
	drawText               = user.NewProc("DrawTextW")
	fillRect               = user.NewProc("FillRect")
	selectObject           = gdi.NewProc("SelectObject")
	setColor               = gdi.NewProc("SetTextColor")
	regularFont, titleFont uintptr
	windowDPI              uintptr
)

const (
	canvasColor = 0xfbF8f6
	inkColor    = 0x402b18
	mutedColor  = 0x796957
	accentColor = 0x695907
)

type rect32 struct{ left, top, right, bottom int32 }
type drawItem struct {
	control, id, item, action, state uint32
	hwnd, dc                         uintptr
	rect                             rect32
	data                             uintptr
}

func pixels(v int32) int32 { return v * int32(windowDPI) / 96 }
func solid(dc, color uintptr) uintptr {
	brush, _, _ := gdi.NewProc("GetStockObject").Call(18) // DC_BRUSH 随设备上下文管理
	gdi.NewProc("SetDCBrushColor").Call(dc, color)
	return brush
}
func paintCard(item *drawItem) {
	dc := item.dc
	r := item.rect
	label := "主控机"
	detail := "本机"
	bg, fg := uintptr(inkColor), uintptr(0xffffff)
	if current != nil && current.host == "" {
		label = "接收端"
	}
	if item.id != centerID {
		d := edge(item.id - cardID)
		label = edgeNames[d]
		detail = "空闲"
		bg = 0xeee9e2
		fg = mutedColor
		if peer := peersByEdge[d]; peer != nil {
			detail = peer.host
			bg = 0xeeeade
			fg = inkColor
		}
		if d == direction {
			bg = accentColor
			fg = 0xffffff
		}
		if dragging == d {
			label = "移动至…"
		}
	}
	fillRect.Call(dc, uintptr(unsafe.Pointer(&r)), solid(dc, bg))
	gdi.NewProc("SetBkMode").Call(dc, 1)
	setColor.Call(dc, fg)
	old, _, _ := selectObject.Call(dc, titleFont)
	defer selectObject.Call(dc, old)
	r.top += pixels(8)
	r.bottom = r.top + pixels(26)
	drawText.Call(dc, uintptr(unsafe.Pointer(wide(label))), 0xffffffff, uintptr(unsafe.Pointer(&r)), 0x25)
	selectObject.Call(dc, regularFont)
	r.top = r.bottom
	r.bottom += pixels(24)
	drawText.Call(dc, uintptr(unsafe.Pointer(wide(detail))), 0xffffffff, uintptr(unsafe.Pointer(&r)), 0x25)
}

const cardID = 200
const centerID = 204

func redrawCards() {
	for _, card := range screenCards {
		user.NewProc("InvalidateRect").Call(card, 0, 0)
	}
	if centerCard != 0 {
		user.NewProc("InvalidateRect").Call(centerCard, 0, 0)
	}
}

var centerCard uintptr
