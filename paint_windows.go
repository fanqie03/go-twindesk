package main

import (
	"fmt"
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
	brandFont              uintptr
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

const boardID = 200

func fill(dc uintptr, r rect32, color uintptr) {
	fillRect.Call(dc, uintptr(unsafe.Pointer(&r)), solid(dc, color))
}

func boardText(dc uintptr, r rect32, font, color uintptr, label string) {
	selectObject.Call(dc, font)
	setColor.Call(dc, color)
	drawText.Call(dc, uintptr(unsafe.Pointer(wide(label))), 0xffffffff, uintptr(unsafe.Pointer(&r)), 0x25)
}

func paintBoard(item *drawItem) {
	dc := item.dc
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	defer gdi.NewProc("RestoreDC").Call(dc, saved)
	gdi.NewProc("SetBkMode").Call(dc, 1)
	box := item.rect
	fill(dc, box, 0xe4ded7)
	fill(dc, rect32{1, 1, box.right - 1, box.bottom - 1}, 0xf5f1ed)
	if len(boardLocal) == 0 {
		return
	}
	if !dragging.valid() {
		all := append(occupiedExcept(-1), boardLocal...)
		boardView = boardViewport(all, box)
	}
	v := boardView
	if preview != nil && boardZoom == 100 {
		// 向画布外侧换边时让预览保持可见。拖动距离仍使用按下时的原始比例。
		all := append(occupiedExcept(dragging), boardLocal...)
		v = fit(preview.appendTo(all), box.right, box.bottom, pixels(24))
	}
	index := 0
	draw := func(group screens, offset point, slot edge) {
		for i, m := range group {
			index++
			a := v.project(m.origin().add(offset))
			b := v.project(m.origin().add(offset).add(point{m.W, m.H}))
			gap := max(int32(1), pixels(2))
			r := rect32{a.x + gap, a.y + gap, b.x - gap, b.y - gap}
			label := fmt.Sprint(index)
			if i == 0 {
				label += " ★"
			}
			name := "本机"
			bg := uintptr(inkColor)
			if slot.valid() {
				name = peersByEdge[slot].host
				bg = [4]uintptr{0x965c21, 0x824d6c, 0x335e91, 0x76512f}[slot]
				if slot == direction {
					bg = accentColor
					fill(dc, rect32{a.x, a.y, b.x, b.y}, 0xc7a62b)
				}
			}
			if offline(slot) {
				bg = mutedColor
			}
			fill(dc, r, bg)
			w, h := r.right-r.left, r.bottom-r.top
			if offline(slot) {
				name = "离线"
			}
			if w < pixels(36) {
				label = fmt.Sprint(index)
			}
			y := (r.top + r.bottom) / 2
			lines := int32(1)
			if slot.valid() && w < pixels(132) {
				name = "对端"
				if !singlePeer() {
					name = fmt.Sprintf("对端 %d", slot+1)
				}
			}
			if w >= pixels(62) && h >= pixels(50) {
				lines = 2
			}
			if w >= pixels(142) && h >= pixels(80) {
				lines = 3
			}
			y -= lines * pixels(12)
			if h >= pixels(22) {
				boardText(dc, rect32{r.left, y, r.right, y + pixels(24)}, titleFont, 0xffffff, label)
			}
			if lines >= 2 {
				boardText(dc, rect32{r.left, y + pixels(24), r.right, y + pixels(48)}, regularFont, 0xffffff, name)
			}
			if lines == 3 {
				boardText(dc, rect32{r.left, y + pixels(48), r.right, y + pixels(72)}, regularFont, 0xf3ebe1, fmt.Sprintf("%d×%d · %d%%", m.W, m.H, m.Scale))
			}
		}
	}
	draw(boardLocal, point{}, -1)
	for i := range peersByEdge {
		d := edge(i)
		r := routeFor(d)
		if d == dragging {
			r = preview
		}
		if r == nil {
			continue
		}
		draw(*r.remote, r.offset, d)
		if offline(d) {
			continue
		}
		for _, path := range r.paths {
			a, b := v.segment(path)
			thick := pixels(3)
			fill(dc, rect32{a.x - thick, a.y - thick, b.x + thick, b.y + thick}, 0xb6e54a)
		}
	}
	if item.state&16 != 0 {
		user.NewProc("DrawFocusRect").Call(dc, uintptr(unsafe.Pointer(&box)))
	}
}

// 主操作采用 owner-draw 是为了与托盘版的青绿色品牌色一致，同时保留原生按钮的
// Tab 焦点、空格触发和禁用状态；按钮仍由标准 WM_COMMAND 处理业务逻辑。
func paintActionButton(item *drawItem) {
	dc := item.dc
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	defer gdi.NewProc("RestoreDC").Call(dc, saved)
	gdi.NewProc("SetBkMode").Call(dc, 1)
	bg, fg := uintptr(accentColor), uintptr(0xffffff)
	if item.id == stopID {
		bg, fg = 0xe4edf1, uintptr(inkColor)
	}
	if item.state&4 != 0 { // ODS_DISABLED
		bg, fg = 0xd5dee2, uintptr(mutedColor)
	} else if item.state&1 != 0 { // ODS_SELECTED
		bg = 0x523f05
	}
	nullPen, _, _ := gdi.NewProc("GetStockObject").Call(8)
	dcBrush, _, _ := gdi.NewProc("GetStockObject").Call(18)
	selectObject.Call(dc, nullPen) // NULL_PEN，圆角矩形只填充不描边
	selectObject.Call(dc, dcBrush)
	gdi.NewProc("SetDCBrushColor").Call(dc, bg)
	r := item.rect
	gdi.NewProc("RoundRect").Call(dc, uintptr(r.left), uintptr(r.top), uintptr(r.right), uintptr(r.bottom), uintptr(pixels(12)), uintptr(pixels(12)))
	var label [128]uint16
	user.NewProc("GetWindowTextW").Call(item.hwnd, uintptr(unsafe.Pointer(&label[0])), uintptr(len(label)))
	selectObject.Call(dc, regularFont)
	setColor.Call(dc, fg)
	textRect := rect32{r.left + pixels(8), r.top, r.right - pixels(8), r.bottom}
	drawText.Call(dc, uintptr(unsafe.Pointer(&label[0])), 0xffffffff, uintptr(unsafe.Pointer(&textRect)), 0x25)
	if item.state&16 != 0 { // ODS_FOCUS
		focus := rect32{r.left + pixels(5), r.top + pixels(4), r.right - pixels(5), r.bottom - pixels(4)}
		user.NewProc("DrawFocusRect").Call(dc, uintptr(unsafe.Pointer(&focus)))
	}
}

// 识别浮层不激活窗口也不抢键盘焦点，定时销毁所有窗口。
var markers []uintptr

func clearMarkers() {
	user.NewProc("KillTimer").Call(window, identifyID)
	for _, h := range markers {
		user.NewProc("DestroyWindow").Call(h)
	}
	markers = nil
}

func identifyLocal() {
	clearMarkers()
	defer physicalCoordinates()()
	for i, m := range boardLocal {
		p := m.center()
		size := uintptr(96 * m.Scale / 100)
		h, _, _ := create.Call(0x08000088, uintptr(unsafe.Pointer(wide("STATIC"))), uintptr(unsafe.Pointer(wide(fmt.Sprintf("本机 %d", i+1)))), 0x80000201, uintptr(p.x)-size/2, uintptr(p.y)-size/2, size, size, window, 0, 0, 0)
		if h != 0 {
			markers = append(markers, h)
			sendMessage.Call(h, 0x30, titleFont, 1)
			user.NewProc("ShowWindow").Call(h, 4)
		}
	}
	timer, _, _ := user.NewProc("SetTimer").Call(window, identifyID, 1800, 0)
	if timer == 0 {
		clearMarkers()
	}
}
