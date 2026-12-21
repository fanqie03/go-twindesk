package main

import (
	"syscall"
	"unsafe"
)

const wmInput = 0x00ff

var (
	registerRaw = user.NewProc("RegisterRawInputDevices")
	getRaw      = user.NewProc("GetRawInputData")
	clipCursor  = user.NewProc("ClipCursor")
	getClip     = user.NewProc("GetClipCursor")
)

type parkedPointer struct {
	window           uintptr
	previous, parked rect32
	clipped          bool
	absolute         point
	haveAbsolute     bool
}

// 只注册通用桌面鼠标。注册按进程生效，只有拿到 controlling 的线程才能持有它。
func registerMouse(window uintptr) error {
	device := struct {
		page, usage uint16
		flags       uint32
		target      uintptr
	}{1, 2, 0x100, window} // RIDEV_INPUTSINK
	if window == 0 {
		device.flags = 1 // RIDEV_REMOVE
	}
	ok, _, err := registerRaw.Call(uintptr(unsafe.Pointer(&device)), 1, unsafe.Sizeof(device))
	if ok == 0 {
		return err
	}
	return nil
}

// 钩子中的屏幕坐标可能已被桌面边缘裁剪。给当前消息循环创建仅接收消息的窗口，
// 从 WM_INPUT 读取独立的相对位移。部分初始化失败也由 control 的 reset 统一回收。
func (p *parkedPointer) listen() error {
	const messageOnly = ^uintptr(2) // HWND_MESSAGE
	window, _, err := create.Call(0, uintptr(unsafe.Pointer(wide("STATIC"))), 0, 0, 0, 0, 0, 0, messageOnly, 0, 0, 0)
	if window == 0 {
		return err
	}
	if err := registerMouse(window); err != nil {
		user.NewProc("DestroyWindow").Call(window)
		return err
	}
	p.window = window
	return nil
}

func (p *parkedPointer) park(pos point) error {
	if err := p.listen(); err != nil {
		return err
	}
	if ok, _, err := getClip.Call(uintptr(unsafe.Pointer(&p.previous))); ok == 0 {
		return err
	}
	// 系统默认范围随虚拟桌面变化，恢复时用 NULL，避免热插拔后锁在旧桌面。
	x, _, _ := metric.Call(76)
	y, _, _ := metric.Call(77)
	w, _, _ := metric.Call(78)
	h, _, _ := metric.Call(79)
	if p.previous == (rect32{int32(x), int32(y), int32(x + w), int32(y + h)}) {
		p.previous = rect32{}
	}
	// RECT 右下角不包含在范围内，1×1 区域保留离开时的物理像素。
	p.parked = rect32{pos.x, pos.y, pos.x + 1, pos.y + 1}
	if ok, _, err := clipCursor.Call(uintptr(unsafe.Pointer(&p.parked))); ok == 0 {
		return err
	}
	p.clipped = true
	return nil
}

func (p *parkedPointer) release() {
	if p.clipped {
		// ClipCursor 是共享系统状态。其他程序已接管时不能覆盖它的新限制。
		var current rect32
		ok, _, _ := getClip.Call(uintptr(unsafe.Pointer(&current)))
		if ok == 0 || current == p.parked {
			var restored uintptr
			if p.previous != (rect32{}) {
				restored, _, _ = clipCursor.Call(uintptr(unsafe.Pointer(&p.previous)))
			}
			if restored == 0 {
				clipCursor.Call(0)
			}
		}
	}
	if p.window != 0 {
		registerMouse(0)
		user.NewProc("DestroyWindow").Call(p.window)
	}
	*p = parkedPointer{}
}

// Windows x64 和 ARM64 的 RAWINPUTHEADER 均为 24 字节，后接 24 字节 RAWMOUSE。
type rawMouse struct {
	kind, size          uint32
	device, param       uintptr
	flags               uint16
	buttons, rawButtons uint32
	delta               point
	extra               uint32
}

func (c *capture) readMouse(handle uintptr) {
	var mouse rawMouse
	size := uint32(unsafe.Sizeof(mouse))
	n, _, _ := syscall.SyscallN(getRaw.Addr(), handle, 0x10000003, uintptr(unsafe.Pointer(&mouse)), uintptr(unsafe.Pointer(&size)), unsafe.Offsetof(mouse.flags))
	if n != unsafe.Sizeof(mouse) || mouse.kind != 0 {
		return
	}
	c.forwardMouse(mouse)
}

func (c *capture) forwardMouse(mouse rawMouse) {
	delta := mouse.delta
	if mouse.flags&1 != 0 {
		// 绝对定位设备报告 0..65535；首帧仅建基准，避免把绝对位置当成大幅位移。
		size := bounds()
		if mouse.flags&2 != 0 {
			w, _, _ := metric.Call(78) // SM_CXVIRTUALSCREEN
			h, _, _ := metric.Call(79)
			size = point{int32(w) - 1, int32(h) - 1}
		}
		pos := point{fromRatio(delta.x, size.x), fromRatio(delta.y, size.y)}
		delta = pos.sub(c.pointer.absolute)
		c.pointer.absolute = pos
		if !c.pointer.haveAbsolute {
			c.pointer.haveAbsolute = true
			return
		}
	}
	if delta != (point{}) {
		c.push(event{motion, delta.x, delta.y})
	}
}
