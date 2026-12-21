//go:build linux && !android

package main

import (
	"errors"
	"sync"
	"time"

	"github.com/ebitengine/purego"
)

// libXtst 依赖 libX11，dlsym 可以同时查找依赖库中的符号。
// 使用运行时加载，缺少库的机器仍能启动并使用 uinput。
type xTestAPI struct {
	openDisplay  func(uintptr) uintptr
	closeDisplay func(uintptr) int32
	query        func(uintptr, *int32, *int32, *int32, *int32) int32
	key          func(uintptr, uint32, int32, uintptr) int32
	button       func(uintptr, uint32, int32, uintptr) int32
	motion       func(uintptr, int32, int32, uintptr) int32
	flush        func(uintptr) int32
	root         func(uintptr) uintptr
	geometry     func(uintptr, uintptr, *uintptr, *int32, *int32, *uint32, *uint32, *uint32, *uint32) int32
	pointer      func(uintptr, uintptr, *uintptr, *uintptr, *int32, *int32, *int32, *int32, *uint32) int32
	absolute     func(uintptr, int32, int32, int32, uintptr) int32
}

var loadXTest = sync.OnceValue(func() *xTestAPI {
	lib, err := purego.Dlopen("libXtst.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	api := new(xTestAPI)
	for name, dest := range map[string]any{
		"XDefaultRootWindow":           &api.root,
		"XGetGeometry":                 &api.geometry,
		"XQueryPointer":                &api.pointer,
		"XTestFakeMotionEvent":         &api.absolute,
		"XOpenDisplay":                 &api.openDisplay,
		"XCloseDisplay":                &api.closeDisplay,
		"XTestQueryExtension":          &api.query,
		"XTestFakeKeyEvent":            &api.key,
		"XTestFakeButtonEvent":         &api.button,
		"XTestFakeRelativeMotionEvent": &api.motion,
		"XFlush":                       &api.flush,
	} {
		addr, err := purego.Dlsym(lib, name)
		if err != nil {
			purego.Dlclose(lib)
			return nil
		}
		purego.RegisterFunc(dest, addr)
	}
	return api
})

type xTestInput struct {
	lastQuery time.Time
	lastMove  time.Time
	api       *xTestAPI
	display   uintptr
	root      uintptr
	dx, dy    int32
}

func openXTest() *xTestInput {
	api := loadXTest()
	if api == nil {
		return nil
	}
	// 每个接收会话独占一个 Display，避免与窗口的事件队列交叉使用。
	d := api.openDisplay(0)
	if d == 0 {
		return nil
	}
	var eventBase, errorBase, major, minor int32
	if api.query(d, &eventBase, &errorBase, &major, &minor) == 0 || major < 2 || (major == 2 && minor < 1) {
		api.closeDisplay(d)
		return nil
	}
	return &xTestInput{api: api, display: d, root: api.root(d)}
}

// 每次入屏重新读取根窗口尺寸，兼容虚拟机动态调整分辨率。
func (x *xTestInput) desktop() point {
	var root uintptr
	var left, top int32
	var width, height, border, depth uint32
	if x.api.geometry(x.display, x.root, &root, &left, &top, &width, &height, &border, &depth) == 0 {
		return point{}
	}
	return point{int32(width) - 1, int32(height) - 1}
}

func (x *xTestInput) position(last point) point {
	// XQueryPointer 要等待 X 服务器回包。连续移动沿用最近一次绝对坐标，
	// 停顿后或每 100ms 重新校准，跟随本地鼠标和应用主动调整的位置。
	now := time.Now()
	if now.Sub(x.lastMove) < 32*time.Millisecond && now.Sub(x.lastQuery) < 100*time.Millisecond {
		return last
	}
	x.lastQuery = now
	var root, child uintptr
	var pos, local point
	var mask uint32
	if x.api.pointer(x.display, x.root, &root, &child, &pos.x, &pos.y, &local.x, &local.y, &mask) == 0 {
		return last
	}
	return pos
}

func (x *xTestInput) moveTo(pos, _ point) error {
	// 使用实际光标位置加物理位移，避免 X11 对相对事件二次加速。
	if x.api.absolute(x.display, -1, pos.x, pos.y, 0) == 0 {
		return errors.New("XTest 鼠标定位失败")
	}
	x.api.flush(x.display)
	x.lastMove = time.Now()
	return nil
}

func (x *xTestInput) close() { x.api.closeDisplay(x.display) }

func (x *xTestInput) write(typ, code uint16, value int32) error {
	d := x.display
	switch typ {
	case uiEvKey:
		if code >= uiBtnLeft && code <= uiBtnExtra {
			// evdev 顺序为左、右、中、后退、前进，X11 的 4–7 留给滚轮。
			button := [...]uint32{1, 3, 2, 8, 9}[code-uiBtnLeft]
			if x.api.button(d, button, value, 0) == 0 {
				return errors.New("XTest 鼠标按键发送失败")
			}
		} else if x.api.key(d, uint32(code)+8, value, 0) == 0 {
			// Xorg 的 evdev 键盘映射从 X 键码 8 开始。
			return errors.New("XTest 键盘输入失败")
		}
	case uiEvRel:
		switch code {
		case uiRelX:
			x.dx = value
		case uiRelY:
			x.dy = value
		case uiRelWheel, uiRelHWheel:
			button := uint32(4)
			if code == uiRelHWheel {
				button = 7
			}
			if value < 0 {
				if code == uiRelHWheel {
					button = 6
				} else {
					button = 5
				}
			}
			// 每格需要两次 X 请求，限制单帧工作量，防止异常对端阻塞接收循环。
			steps := max(int32(-120), min(value, int32(120)))
			if steps < 0 {
				steps = -steps
			}
			for range steps {
				if x.api.button(d, button, 1, 0) == 0 || x.api.button(d, button, 0, 0) == 0 {
					return errors.New("XTest 滚轮输入失败")
				}
			}
		}
	case uiEvSyn:
		if x.dx != 0 || x.dy != 0 {
			if x.api.motion(d, x.dx, x.dy, 0) == 0 {
				return errors.New("XTest 鼠标移动失败")
			}
			x.dx, x.dy = 0, 0
		}
		x.api.flush(d)
	}
	return nil
}
