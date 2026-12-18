//go:build darwin && !ios

package main

import (
	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/ui"
	"net"
	"strings"
	"unicode/utf16"
)

// Quartz 使用主屏幕左上角为原点，坐标单位为逻辑点，避免 Retina 缩放导致偏移。
type cgPoint struct{ X, Y float64 }
type cgRect struct{ Origin, Size cgPoint }

var (
	activeDisplays func(uint32, *uint32, *uint32) int32
	displayMode    func(uint32) uintptr
	modePixels     func(uintptr) uintptr
	mainDisplay    func() uint32
	displayBounds  func(uint32) cgRect
	createEvent    func(uintptr) uintptr
	location       func(uintptr) cgPoint
	mouseEvent     func(uintptr, uint32, cgPoint, uint32) uintptr
	keyboardEvent  func(uintptr, uint16, bool) uintptr
	unicodeString  func(uintptr, uintptr, *uint16)
	scrollEvent    func(uintptr, uint32, uint32, int32, int32, int32) uintptr
	postEvent      func(uint32, uintptr)
	releaseEvent   func(uintptr)
	trusted        func() bool
	setFlags       func(uintptr, uint64)
)

func initQuartz() error {
	lib, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	for symbol, fn := range map[string]any{
		"CGGetActiveDisplayList": &activeDisplays, "CGDisplayCopyDisplayMode": &displayMode, "CGDisplayModeGetPixelWidth": &modePixels,
		"CGMainDisplayID": &mainDisplay, "CGDisplayBounds": &displayBounds,
		"CGEventCreate": &createEvent, "CGEventGetLocation": &location,
		"CGEventCreateMouseEvent": &mouseEvent, "CGEventCreateKeyboardEvent": &keyboardEvent,
		"CGEventKeyboardSetUnicodeString": &unicodeString, "CGEventCreateScrollWheelEvent2": &scrollEvent,
		"CGEventPost": &postEvent, "CFRelease": &releaseEvent, "AXIsProcessTrusted": &trusted, "CGEventSetFlags": &setFlags,
	} {
		purego.RegisterLibFunc(fn, lib, symbol)
	}
	loadTap(lib)
	enumerateScreens = macScreens
	return nil
}
func bounds() point {
	s := displayBounds(mainDisplay()).Size
	return point{int32(s.X) - 1, int32(s.Y) - 1}
}
func cursor() (point, bool) {
	e := createEvent(0)
	if e == 0 {
		return point{}, false
	}
	defer releaseEvent(e)
	p := location(e)
	return point{int32(p.X), int32(p.Y)}, true
}

// 只在单个接收会话内修改状态，断线释放事件也经过同一条路径。
var pressedMouse [5]bool
var heldModifiers = map[int32]uint64{}

func post(e uintptr) bool {
	if e == 0 {
		return false
	}
	var flags uint64
	for _, mask := range heldModifiers {
		flags |= mask
	}
	setFlags(e, flags)
	postEvent(0, e)
	releaseEvent(e)
	return true
}
func move(p point) {
	kind, btn := uint32(5), uint32(0)
	for i, down := range pressedMouse {
		if down {
			kind = []uint32{6, 7, 27, 27, 27}[i]
			btn = uint32(i)
			break
		}
	}
	post(mouseEvent(0, kind, cgPoint{float64(p.x), float64(p.y)}, btn))
}

// 将 Windows 虚拟键转为 Mac 的物理键码；本地输入法负责键盘布局。
var macKeys = map[int32]uint16{
	8: 51, 9: 48, 13: 36, 27: 53, 32: 49, 33: 116, 34: 121, 35: 119, 36: 115, 37: 123, 38: 126, 39: 124, 40: 125, 46: 117,
	91: 55, 92: 54, 160: 56, 161: 60, 162: 59, 163: 62, 164: 58, 165: 61,
	186: 41, 187: 24, 188: 43, 189: 27, 190: 47, 191: 44, 192: 50, 219: 33, 220: 42, 221: 30, 222: 39,
}

func init() {
	hasReceiver = true
	desktopTools = func(p *panel) {
		on := ui.NewSignal(clipEnabled.Load())
		ui.Row().Children(func() {
			ui.Button(func() string {
				if on.Get() {
					return "关闭剪贴板同步"
				}
				return "开启剪贴板同步"
			}).OnClick(func() { on.Set(toggleClipboard(func() *session { return p.link })) })
			ui.Button("发送或拖入文件").OnClick(func() { chooseFile(p.link) }).OnFileDrop(func(files []string) {
				if len(files) == 1 {
					sendFileTo(p.link, files[0])
				}
			})
		})
	}
	for i, k := range []uint16{0, 11, 8, 2, 14, 3, 5, 4, 34, 38, 40, 37, 46, 45, 31, 35, 12, 15, 1, 17, 32, 9, 13, 7, 16, 6} {
		macKeys[65+int32(i)] = k
	}
	for i, k := range []uint16{29, 18, 19, 20, 21, 23, 22, 26, 28, 25} {
		macKeys[48+int32(i)] = k
	}
	for i, k := range []uint16{122, 120, 99, 118, 96, 97, 98, 100, 101, 109, 103, 111} {
		macKeys[112+int32(i)] = k
	}
}

var modifierMasks = map[int32]uint64{160: 1 << 17, 161: 1 << 17, 162: 1 << 18, 163: 1 << 18, 164: 1 << 19, 165: 1 << 19, 91: 1 << 20, 92: 1 << 20}

func inject(e event) bool {
	if e.Kind == key {
		code, known := macKeys[e.A]
		if !known {
			return true
		}
		down := e.B&2 == 0
		if mask, ok := modifierMasks[e.A]; ok {
			if down {
				heldModifiers[e.A] = mask
			} else {
				delete(heldModifiers, e.A)
			}
		}
		return post(keyboardEvent(0, code, down))
	}
	if e.A == 2048 || e.A == 4096 {
		v, h := e.B/10, int32(0)
		if e.A == 4096 {
			v, h = 0, -v
		}
		return post(scrollEvent(0, 0, 2, v, h, 0))
	}
	p, ok := cursor()
	if !ok {
		return false
	}
	var btn uint32
	switch e.A {
	case 8, 16:
		btn = 1
	case 32, 64:
		btn = 2
	case 128, 256:
		btn = uint32(e.B) + 2
	}
	down := e.A == 2 || e.A == 8 || e.A == 32 || e.A == 128
	kind := []uint32{1, 3, 25, 25, 25}[btn]
	if !down {
		kind++
	}
	pressedMouse[btn] = down
	return post(mouseEvent(0, kind, cgPoint{float64(p.x), float64(p.y)}, btn))
}
func typeRune(r rune) bool {
	units := utf16.Encode([]rune{r})
	for _, down := range []bool{true, false} {
		e := keyboardEvent(0, 0, down)
		if e == 0 {
			return false
		}
		unicodeString(e, uintptr(len(units)), &units[0])
		post(e)
	}
	return true
}

// macOS 仅在用户主动选择接收且授予辅助功能权限后开始监听。
func receiverControls(p *panel) {
	physicalControls(p)
	ui.Button("检查更新").OnClick(func() { go checkRelease(true) })
	var ips []string
	list, _ := net.InterfaceAddrs()
	for _, addr := range list {
		if n, ok := addr.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			ips = append(ips, n.IP.String())
		}
	}
	ui.Text("本机 IPv4  " + strings.Join(ips, "  ")).Selectable()
	ui.Button("作为被控机等待连接").OnClick(func() {
		if trusted == nil {
			if err := initQuartz(); err != nil {
				p.status.Set("无法加载系统辅助功能")
				return
			}
		}
		if !trusted() {
			p.status.Set("请在系统设置 → 隐私与安全性 → 辅助功能中允许 TwinDesk")
			return
		}
		p.start("", receive)
	})
}

// CGDisplayBounds 与 CGEventGetLocation 使用相同的全局逻辑坐标。
func macScreens() screens {
	var ids [maxScreens]uint32
	var count uint32
	if activeDisplays(maxScreens, &ids[0], &count) != 0 || count == 0 {
		ids[0] = mainDisplay()
		count = 1
	}
	list := make(screens, 0, count)
	primary := mainDisplay()
	for _, id := range ids[:count] {
		r := displayBounds(id)
		scale := int32(100)
		if mode := displayMode(id); mode != 0 {
			if r.Size.X > 0 {
				scale = int32(float64(modePixels(mode))*100/r.Size.X + 0.5)
			}
			releaseEvent(mode)
		}
		list = append(list, monitor{id, int32(r.Origin.X), int32(r.Origin.Y), int32(r.Size.X), int32(r.Size.Y), scale})
		if id == primary {
			i := len(list) - 1
			list[i], list[0] = list[0], list[i]
		}
	}
	return list.normalized()
}
func physicalCoordinates() func() { return func() {} }
