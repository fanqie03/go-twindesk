package main

import (
	"context"
	"errors"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	user       = syscall.NewLazyDLL("user32.dll")
	metric     = user.NewProc("GetSystemMetrics")
	getPos     = user.NewProc("GetCursorPos")
	setPos     = user.NewProc("SetCursorPos")
	keyState   = user.NewProc("GetAsyncKeyState")
	hook       = user.NewProc("SetWindowsHookExW")
	unhook     = user.NewProc("UnhookWindowsHookEx")
	next       = user.NewProc("CallNextHookEx")
	getMessage = user.NewProc("GetMessageW")
	sendInput  = user.NewProc("SendInput")
	mouseCB    = syscall.NewCallback(mouseHook)
	keyboardCB = syscall.NewCallback(keyHook)
	// 仅在主控端的专用消息线程读写 active，每次只允许一个会话。
	active *capture
)

type point struct{ x, y int32 }

func cursor() (point, bool) {
	var p point
	ok, _, _ := getPos.Call(uintptr(unsafe.Pointer(&p)))
	return p, ok != 0
}

func move(p point) { setPos.Call(uintptr(p.x), uintptr(p.y)) }

func bounds() point {
	w, _, _ := metric.Call(0)
	h, _, _ := metric.Call(1)
	return point{max(1, int32(w)-1), max(1, int32(h)-1)}
}

func proportional(y, height int32) int32 { return min(height, max(0, y)) * 65535 / height }

func fromRatio(r, height int32) int32 { return min(65535, max(0, r)) * height / 65535 }

type capture struct {
	out               chan<- event
	anchor            point
	returning, failed bool
}

// 钩子回调不可阻塞。队列积压时终止会话，由接收端统一释放按键。
func (c *capture) push(e event) {
	select {
	case c.out <- e:
	default:
		c.failed = true
	}
}

func pass(n, msg, data uintptr) uintptr { v, _, _ := next.Call(0, n, msg, data); return v }

func keyHook(n, msg uintptr, k *struct{ vk, scan, flags uint32 }) uintptr {
	if n != 0 || k.flags&16 != 0 {
		return pass(n, msg, uintptr(unsafe.Pointer(k)))
	}
	if k.vk == 0x7b {
		active.returning = true
		return 1
	}
	if !active.returning {
		active.push(event{key, int32(k.vk), int32(k.flags&1 | (k.flags>>6)&2)})
	}
	return 1
}

var mouseFlags = map[uintptr]int32{0x201: 2, 0x202: 4, 0x204: 8, 0x205: 16, 0x207: 32, 0x208: 64, 0x20a: 2048, 0x20b: 128, 0x20c: 256, 0x20e: 4096}

func mouseHook(n, msg uintptr, m *struct {
	p           point
	data, flags uint32
}) uintptr {
	if n != 0 || m.flags&1 != 0 {
		return pass(n, msg, uintptr(unsafe.Pointer(m)))
	}
	if active.returning {
		return 1
	}
	if msg == 0x200 {
		active.push(event{motion, m.p.x - active.anchor.x, m.p.y - active.anchor.y})
	} else if flag, ok := mouseFlags[msg]; ok {
		active.push(event{button, flag, int32(m.data) >> 16})
	}
	return 1
}

func idleKeys() bool {
	for i := uintptr(1); i < 256; i++ {
		state, _, _ := keyState.Call(i)
		if state&0x8000 != 0 {
			return false
		}
	}
	return true
}

// 切换前检查屏幕边缘，跨屏后才安装键鼠钩子。线程退出时始终恢复光标。
func control(ctx context.Context, direction edge, in <-chan event, out chan<- event, report func(string, bool)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	timer, _, err := user.NewProc("SetTimer").Call(0, 0, 20, 0)
	if timer == 0 {
		return err
	}
	defer user.NewProc("KillTimer").Call(0, timer)
	var mouse, keyboard uintptr
	var home point
	reset := func() {
		if keyboard != 0 {
			unhook.Call(keyboard)
			keyboard = 0
		}
		if mouse != 0 {
			unhook.Call(mouse)
			mouse = 0
		}
		if active != nil {
			active = nil
			move(home)
		}
	}
	defer reset()
	armed := false
	var msg [48]byte
	for {
		ok, _, err := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ok) < 0 {
			return err
		}
		if ok == 0 || ctx.Err() != nil {
			return nil
		}
		if active != nil && active.failed {
			return errors.New("输入队列已满")
		}
		select {
		case e := <-in:
			if e.Kind != leave {
				return errors.New("无效返回事件")
			}
			if active != nil {
				active.returning = true
				home = direction.position(e.A, 24, bounds())
			}
		default:
		}
		if active != nil {
			if active.returning {
				reset()
				select {
				case out <- event{Kind: leave}:
				case <-ctx.Done():
					return nil
				}
				report("已连接  ·  正在控制本机", false)
			}
			continue
		}
		p, valid := cursor()
		if !valid {
			continue
		}
		size := bounds()
		if p.x < 0 || p.x > size.x || p.y < 0 || p.y > size.y {
			continue
		}
		// 离开边缘后重新允许切换，防止返回时连续触发。
		distance := direction.distance(p, size)
		if distance > 6 {
			armed = true
		}
		if !armed || distance != 0 || !idleKeys() {
			continue
		}
		armed = false
		home = direction.position(direction.ratio(p, size), 24, size)
		active = &capture{out: out, anchor: point{size.x / 2, size.y / 2}}
		move(active.anchor)
		mouse, _, err = hook.Call(14, mouseCB, 0, 0)
		if mouse == 0 {
			return err
		}
		keyboard, _, err = hook.Call(13, keyboardCB, 0, 0)
		if keyboard == 0 {
			return err
		}
		active.push(event{enter, direction.ratio(p, size), int32(direction)})
		report("正在控制"+edgeNames[direction]+"电脑  ·  F12 返回", false)
	}
}

// Windows x64 的 INPUT 结构共 40 字节，键盘和鼠标共用的联合体从偏移 8 开始。
func inject(e event) bool {
	var input [10]uint32
	if e.Kind == key {
		input[0] = 1
		input[2] = uint32(e.A)
		input[3] = uint32(e.B)
	} else {
		input[4] = uint32(e.B)
		input[5] = uint32(e.A)
	}
	count, _, _ := sendInput.Call(1, uintptr(unsafe.Pointer(&input)), 40)
	return count == 1
}

func releaseFor(e event) (event, bool) {
	if e.Kind == key {
		e.B |= 2
		return e, true
	}
	switch e.A {
	case 2, 8, 32, 128:
		e.A *= 2
	case 4, 16, 64, 256:
	// 已是释放事件，重复处理仍返回相同结果。
	default:
		return event{}, false
	}
	return e, true
}

func receive(ctx context.Context, in <-chan event, out chan<- event) error {
	// 只记录本次远程输入按下的键，切回、断线及报错共用一条清理路径。
	held := map[event]bool{}
	release := func() {
		for e := range held {
			inject(e)
			delete(held, e)
		}
	}
	defer release()
	enabled := false
	var size point
	var entry edge
	for {
		var e event
		select {
		case <-ctx.Done():
			return nil
		case e = <-in:
		}
		switch e.Kind {
		case enter:
			if !edge(e.B).valid() {
				return errors.New("无效屏幕方向")
			}
			entry = edge(e.B).opposite()
			size = bounds()
			move(entry.position(e.A, 8, size))
			enabled = true
		case leave:
			release()
			enabled = false
		case motion:
			if !enabled {
				continue
			}
			p, ok := cursor()
			if !ok {
				return errors.New("无法读取鼠标位置")
			}
			// 先判断是否越过入口边，再裁剪坐标，避免拖动或沿边移动时误切回。
			nextPos := point{p.x + e.A, p.y + e.B}
			distance := entry.distance(nextPos, size)
			if distance <= 0 && distance < entry.distance(p, size) && len(held) == 0 {
				enabled = false
				select {
				case out <- event{leave, entry.ratio(nextPos, size), 0}:
				case <-ctx.Done():
					return nil
				}
			} else {
				move(point{min(size.x, max(0, nextPos.x)), min(size.y, max(0, nextPos.y))})
			}
		case button, key:
			if !enabled {
				continue
			}
			up, paired := releaseFor(e)
			if e.Kind == key && (e.A < 1 || e.A > 254 || e.B & ^int32(3) != 0) {
				return errors.New("无效按键")
			}
			if e.Kind == button && paired {
				if e.A == 128 || e.A == 256 {
					if e.B != 1 && e.B != 2 {
						return errors.New("无效侧键")
					}
				} else if e.B != 0 {
					return errors.New("无效鼠标数据")
				}
			}
			if e.Kind == button && !paired && e.A != 2048 && e.A != 4096 {
				return errors.New("无效鼠标事件")
			}
			if !inject(e) {
				return errors.New("无法发送输入")
			}
			if paired {
				if e == up {
					delete(held, up)
				} else {
					held[up] = true
				}
			}
		default:
			return errors.New("无效事件")
		}
	}
}
