package main

import (
	"context"
	"errors"
	"runtime"
	"sync/atomic"
	"syscall"
	"unicode/utf16"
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
	// 仅持有控制权的钩子线程可读写 active。其他线程只检查原子标记。
	active *capture
)

// 不同连接各自保有网络队列，但任意时刻只有一组系统钩子可转发输入。
var controlling atomic.Bool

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
func control(ctx context.Context, link *session, in <-chan event, out chan<- event, report func(string, bool)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	timer, _, err := user.NewProc("SetTimer").Call(0, 0, 20, 0)
	if timer == 0 {
		return err
	}
	defer user.NewProc("KillTimer").Call(0, timer)
	var mouse, keyboard uintptr
	var home point
	var local *capture
	reset := func() {
		if keyboard != 0 {
			unhook.Call(keyboard)
			keyboard = 0
		}
		if mouse != 0 {
			unhook.Call(mouse)
			mouse = 0
		}
		if local != nil {
			local = nil
			active = nil
			move(home)
			controlling.Store(false)
		}
	}
	defer reset()
	armed := false
	direction := edge(link.position.Load())
	var msg [48]byte
	for {
		ok, _, err := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ok) < 0 {
			return err
		}
		if ok == 0 || ctx.Err() != nil {
			return nil
		}
		if local != nil && local.failed {
			return errors.New("输入队列已满")
		}
		select {
		case e := <-in:
			if e.Kind != leave {
				return errors.New("无效返回事件")
			}
			if local != nil {
				local.returning = true
				home = direction.position(e.A, 24, bounds())
			}
		default:
		}
		if local != nil {
			if local.returning {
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
		if controlling.Load() {
			armed = false
			continue
		}
		// 只在本地控制时采用新布局，保证一次跨屏往返使用同一条边。
		if nextEdge := edge(link.position.Load()); nextEdge != direction {
			direction = nextEdge
			armed = false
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
		if !armed || distance != 0 || !idleKeys() || !controlling.CompareAndSwap(false, true) {
			continue
		}
		armed = false
		home = direction.position(direction.ratio(p, size), 24, size)
		local = &capture{out: out, anchor: point{size.x / 2, size.y / 2}}
		active = local
		move(local.anchor)
		mouse, _, err = hook.Call(14, mouseCB, 0, 0)
		if mouse == 0 {
			return err
		}
		keyboard, _, err = hook.Call(13, keyboardCB, 0, 0)
		if keyboard == 0 {
			return err
		}
		local.push(event{enter, direction.ratio(p, size), int32(direction)})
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

// 移动端输入法提交的是 Unicode 文本，按 UTF-16 代码单元成对发送。
func typeRune(r rune) bool {
	for _, unit := range utf16.Encode([]rune{r}) {
		for _, flags := range []uint32{4, 6} {
			input := [10]uint32{1, 0, uint32(unit) << 16, flags}
			n, _, _ := sendInput.Call(1, uintptr(unsafe.Pointer(&input)), 40)
			if n != 1 {
				return false
			}
		}
	}
	return true
}
