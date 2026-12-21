//go:build linux && !android

package main

import (
	"errors"
	"sync"
	"time"

	"github.com/ebitengine/purego"
)

// 光标绘制独立于输入注入。Wayland 下仅用 XWayland 显示透明窗口，
// 输入仍由 uinput 送到合成器，避免鼠标只能操作 X11 应用。
type cursorMarker struct {
	lastRaise             time.Time
	display, root, window uintptr
	size                  point
	geometry              func(uintptr, uintptr, *uintptr, *int32, *int32, *uint32, *uint32, *uint32, *uint32) int32
	closeDisplay          func(uintptr) int32
	syncDisplay           func(uintptr, int32) int32
	raise                 func(uintptr, uintptr) int32
	visible               bool
	move                  func(uintptr, uintptr, int32, int32) int32
	mapRaised, unmap      func(uintptr, uintptr) int32
}

// XSetWindowAttributes 的 LP64 布局，Linux amd64 和 arm64 相同。
type markerAttributes struct {
	background, backgroundPixel, border, borderPixel uintptr
	bitGravity, winGravity, backingStore             int32
	backingPlanes, backingPixel                      uintptr
	saveUnder                                        int32
	eventMask, propagate                             uintptr
	overrideRedirect                                 int32
	colormap, cursor                                 uintptr
}

// XShape 会在 Display 上注册清理回调，库的生存期必须覆盖 XCloseDisplay。
var loadShape = sync.OnceValues(func() (uintptr, error) {
	return purego.Dlopen("libXext.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
})

func newCursorMarker() (*cursorMarker, error) {
	var openDisplay func(uintptr) uintptr
	var rootWindow func(uintptr) uintptr
	var atom func(uintptr, string, int32) uintptr
	var property func(uintptr, uintptr, uintptr, uintptr, int32, int32, *uintptr, int32) int32
	var create func(uintptr, uintptr, int32, int32, uint32, uint32, uint32, uintptr, uintptr) uintptr
	var change func(uintptr, uintptr, uintptr, *markerAttributes) int32
	var version func(uintptr, *int32, *int32) int32
	type rectangle struct {
		x, y          int16
		width, height uint16
	}
	var shape func(uintptr, uintptr, int32, int32, int32, *rectangle, int32, int32, int32)
	marker := new(cursorMarker)
	// Shape 1.1 允许清空输入区域，标记不会遮挡图标悬停、点击或拖放。
	lib, err := loadShape()
	if err != nil {
		return nil, errors.New("缺少 libXext.so.6")
	}
	for name, dest := range map[string]any{
		"XOpenDisplay": &openDisplay, "XDefaultRootWindow": &rootWindow,
		"XGetGeometry": &marker.geometry, "XSync": &marker.syncDisplay, "XCloseDisplay": &marker.closeDisplay,
		"XRaiseWindow": &marker.raise, "XInternAtom": &atom, "XChangeProperty": &property,
		"XCreateSimpleWindow": &create, "XChangeWindowAttributes": &change,
		"XShapeQueryVersion": &version, "XShapeCombineRectangles": &shape,
		"XMoveWindow": &marker.move, "XMapRaised": &marker.mapRaised, "XUnmapWindow": &marker.unmap,
	} {
		addr, err := purego.Dlsym(lib, name)
		if err != nil {
			return nil, errors.New("无法加载 " + name)
		}
		purego.RegisterFunc(dest, addr)
	}
	display := openDisplay(0)
	if display == 0 {
		return nil, errors.New("无法连接 X11 或 XWayland")
	}
	marker.display = display
	marker.root = rootWindow(display)
	var major, minor int32
	if version(display, &major, &minor) == 0 || major < 1 || (major == 1 && minor < 1) {
		marker.closeDisplay(display)
		return nil, errors.New("缺少 XShape 1.1")
	}
	// 两层窗口分别构成深色轮廓和浅色填充，箭头尖端就是点击坐标。
	// 由 X 服务器维护背景和形状，无需额外的重绘循环。
	marker.window = create(display, marker.root, 0, 0, 16, 22, 0, 0, 0x102333)
	change(display, marker.window, 1<<9, &markerAttributes{overrideRedirect: 1})
	// 将浮层标为提示窗口，避免窗口管理器将它作为普通应用居中或抢走焦点。
	kind := atom(display, "_NET_WM_WINDOW_TYPE", 0)
	tooltip := atom(display, "_NET_WM_WINDOW_TYPE_TOOLTIP", 0)
	property(display, marker.window, kind, 4, 32, 0, &tooltip, 1) // XA_ATOM, PropModeReplace
	inner := create(display, marker.window, 0, 0, 16, 22, 0, 0, 0x65ffe1)
	var outline, fill []rectangle
	for y := int16(0); y < 16; y++ {
		outline = append(outline, rectangle{0, y, uint16(y + 1), 1})
		if y >= 3 && y < 15 {
			fill = append(fill, rectangle{1, y, uint16(y - 2), 1})
		}
	}
	for y := int16(13); y < 22; y++ {
		x := int16(5) + (y-13)/2
		outline = append(outline, rectangle{x, y, 5, 1})
		if y < 21 {
			fill = append(fill, rectangle{x + 1, y, 3, 1})
		}
	}
	for y := int16(15); y < 20; y++ {
		outline = append(outline, rectangle{0, y, uint16(20 - y), 1})
		if y < 18 {
			fill = append(fill, rectangle{1, y, uint16(18 - y), 1})
		}
	}
	shape(display, marker.window, 0, 0, 0, &outline[0], int32(len(outline)), 0, 0)
	shape(display, inner, 0, 0, 0, &fill[0], int32(len(fill)), 0, 0)
	shape(display, marker.window, 2, 0, 0, nil, 0, 0, 0)
	shape(display, inner, 2, 0, 0, nil, 0, 0, 0)
	marker.mapRaised(display, inner)
	return marker, nil
}

// GDK 报告的逻辑桌面和 XWayland 根窗口可能采用不同缩放。每次进入时
// 获取一次实际绘制范围，后续位移只转换坐标，不逐帧请求桌面尺寸。
func (m *cursorMarker) show(pos, size point) {
	if !m.visible {
		m.size = size
		var root uintptr
		var x, y int32
		var w, h, border, depth uint32
		if m.geometry(m.display, m.root, &root, &x, &y, &w, &h, &border, &depth) != 0 && w > 1 && h > 1 {
			m.size = point{int32(w) - 1, int32(h) - 1}
		}
	}
	x := int32((int64(pos.x)*int64(m.size.x) + int64(size.x/2)) / int64(size.x))
	y := int32((int64(pos.y)*int64(m.size.y) + int64(size.y/2)) / int64(size.y))
	m.move(m.display, m.window, x, y)
	now := time.Now()
	if !m.visible {
		m.mapRaised(m.display, m.window)
		m.visible = true
		m.lastRaise = now
	} else if now.Sub(m.lastRaise) >= 250*time.Millisecond {
		// 窗口管理器会为置顶重新计算层叠关系，仅在移动期间低频恢复层级。
		m.raise(m.display, m.window)
		m.lastRaise = now
	}
	m.syncDisplay(m.display, 0)
}

func (m *cursorMarker) hide() {
	if m.visible {
		m.unmap(m.display, m.window)
		m.syncDisplay(m.display, 0)
		m.visible = false
	}
}

// 只有接收循环提交位置，只有绘制协程操作独立的 X 连接。XSync 等待服务器
// 处理完当前请求，避免绘图命令在虚拟机中排长队。静止时阻塞等待，无定时轮询。
type cursorFrame struct{ pos, size point }
type cursorPainter struct {
	frames chan cursorFrame
	done   chan struct{}
}

func startCursorPainter(window *cursorMarker) *cursorPainter {
	p := &cursorPainter{frames: make(chan cursorFrame, 1), done: make(chan struct{})}
	go func() {
		defer close(p.done)
		defer window.closeDisplay(window.display)
		for frame := range p.frames {
			if frame.size == (point{}) {
				window.hide()
			} else {
				window.show(frame.pos, frame.size)
			}
		}
	}()
	return p
}

func (p *cursorPainter) show(pos, size point) {
	if p == nil {
		return
	}
	// 单生产者先取走尚未绘制的旧位置，写入时槽位一定可用。末次移动也会显示。
	select {
	case <-p.frames:
	default:
	}
	p.frames <- cursorFrame{pos, size}
}

func (p *cursorPainter) hide() { p.show(point{}, point{}) }
func (p *cursorPainter) close() {
	close(p.frames)
	<-p.done
}
