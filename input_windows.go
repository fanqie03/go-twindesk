package main

import (
	"context"
	"errors"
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
var controlling controlGate

// 偶数表示本机，奇数表示远端。一次完整往返也会改变代数，避免慢一拍的
// 其他连接使用旧的边缘命中结果，在 F12 刚返回时再次接管。
type controlGate struct{ generation atomic.Uint64 }

func (g *controlGate) Load() bool { return g.generation.Load()&1 != 0 }

func (g *controlGate) acquire(observed uint64) bool {
	return observed&1 == 0 && g.generation.CompareAndSwap(observed, observed+1)
}

func (g *controlGate) release() { g.generation.Add(1) }

// LazyProc.Call 会让参数切片和坐标逃逸到堆。轮询和逐帧移动使用同步 SyscallN，
// 指针在调用表达式内转换，Windows 返回后不再持有这些缓冲区。
func cursor() (point, bool) {
	var p point
	ok, _, _ := syscall.SyscallN(getPos.Addr(), uintptr(unsafe.Pointer(&p)))
	return p, ok != 0
}

func move(p point) { syscall.SyscallN(setPos.Addr(), uintptr(p.x), uintptr(p.y)) }

func bounds() point {
	w, _, _ := metric.Call(0)
	h, _, _ := metric.Call(1)
	return point{max(1, int32(w)-1), max(1, int32(h)-1)}
}

type capture struct {
	out               chan<- event
	pointer           parkedPointer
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

func pass(n, msg, data uintptr) uintptr {
	v, _, _ := syscall.SyscallN(next.Addr(), 0, n, msg, data)
	return v
}

func keyHook(n, msg uintptr, k *struct{ vk, scan, flags uint32 }) uintptr {
	if n != 0 || k.flags&16 != 0 {
		return pass(n, msg, uintptr(unsafe.Pointer(k)))
	}
	if k.vk == 0x7b {
		active.returning = true
		// 低级钩子在 GetMessage 内回调，唤醒所属线程，静止时也立即退出捕获。
		user.NewProc("PostMessageW").Call(active.pointer.window, 0, 0, 0)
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
		// 放行移动以便 Windows 生成 WM_INPUT，本机指针已限制在离开点。
		return pass(n, msg, uintptr(unsafe.Pointer(m)))
	} else if flag, ok := mouseFlags[msg]; ok {
		active.push(event{button, flag, int32(m.data) >> 16})
	}
	return 1
}

func idleKeys() bool {
	for i := uintptr(1); i < 256; i++ {
		state, _, _ := syscall.SyscallN(keyState.Addr(), i)
		if state&0x8000 != 0 {
			return false
		}
	}
	return true
}

// 切换前检查屏幕边缘，跨屏后才安装键鼠钩子。线程退出时始终恢复光标。
func control(ctx context.Context, link *session, in <-chan event, out chan<- event, report func(string, bool)) error {
	defer physicalCoordinates()()
	displays := displayContext(ctx)
	timer, _, err := user.NewProc("SetTimer").Call(0, 0, 20, 0)
	if timer == 0 {
		return err
	}
	defer user.NewProc("KillTimer").Call(0, timer)
	var mouse, keyboard uintptr
	var trip crossing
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
			local.pointer.release()
			local = nil
			active = nil
			move(trip.safeHome())
			controlling.release()
		}
	}
	defer reset()
	armed := false
	observed := controlling.generation.Load()
	direction := edge(link.position.Load())
	var msg struct {
		hwnd           uintptr
		id             uint32
		wParam, lParam uintptr
		time           uint32
		pos            point
		private        uint32
	}
	for {
		ok, _, messageErr := syscall.SyscallN(getMessage.Addr(), uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ok) < 0 {
			return messageErr
		}
		if ok == 0 || ctx.Err() != nil {
			return nil
		}
		if msg.id == wmInput {
			if local != nil && !local.returning && msg.hwnd == local.pointer.window {
				local.readMouse(msg.lParam)
			}
			// 前台原始输入由 DefWindowProc 释放系统消息资源。
			if msg.wParam == 0 {
				defaultProc.Call(msg.hwnd, uintptr(msg.id), msg.wParam, msg.lParam)
			}
		}
		// 钩子超时被系统移除时，仍由当前持有者检查 F12 的物理状态。
		if local != nil && msg.id == 0x113 && !local.returning {
			state, _, _ := syscall.SyscallN(keyState.Addr(), 0x7b)
			local.returning = state&0x8000 != 0
		}
		if local != nil && local.failed {
			return errors.New("输入队列已满")
		}
		if local != nil && local.returning {
			trip.home = trip.manualHome(enumerateScreens())
		}
		select {
		case e := <-in:
			if e.Kind != leave && e.Kind != leaveScreen {
				return errors.New("无效返回事件")
			}
			if local != nil && !local.returning {
				local.returning = true
				trip.home = trip.returned(e)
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
		generation := controlling.generation.Load()
		if generation != observed {
			observed = generation
			armed = false
		}
		if observed&1 != 0 {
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
		candidate, hit := displays.crossingAt(p, direction, &armed)
		if !hit || !idleKeys() || !controlling.acquire(observed) {
			continue
		}
		armed = false
		trip = candidate
		local = &capture{out: out}
		active = local
		if err := local.pointer.park(trip.home); err != nil {
			return err
		}
		mouse, _, err = hook.Call(14, mouseCB, 0, 0)
		if mouse == 0 {
			return err
		}
		keyboard, _, err = hook.Call(13, keyboardCB, 0, 0)
		if keyboard == 0 {
			return err
		}
		if trip.entry.Kind == enterScreen {
			local.push(trip.placement)
		}
		local.push(trip.entry)
		report("正在控制"+edgeNames[trip.side]+"电脑  ·  F12 返回", false)
	}
}

// Windows x64 与 ARM64 的 INPUT 结构都是 40 字节：指针同宽 8 字节，
// 键盘和鼠标共用的联合体从偏移 8 开始，因此这里按 uint32 数组手工布局，
// 不必区分架构。若将来支持 32 位 Windows，结构会变成 28 字节，这段需要重写。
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
