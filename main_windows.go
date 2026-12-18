package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
)

func addresses() string {
	var ips []string
	list, _ := net.InterfaceAddrs()
	for _, a := range list {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			ips = append(ips, n.IP.String())
		}
	}
	if len(ips) == 0 {
		return "未找到局域网 IPv4"
	}
	return strings.Join(ips, "   ")
}

var (
	create                                               = user.NewProc("CreateWindowExW")
	setText                                              = user.NewProc("SetWindowTextW")
	enable                                               = user.NewProc("EnableWindow")
	defaultProc                                          = user.NewProc("DefWindowProcW")
	window, edit, status, connect, listen, confirm, stop uintptr
	deviceList, layoutList                               uintptr
	current                                              *session // 仅用于正在配对的连接或本机接收模式
	peersByEdge                                          [4]*session
	connectedList                                        uintptr
	closing                                              bool
)

const (
	connectID = 100 + iota
	listenID
	confirmID
	stopID
	deviceID
	layoutID
)

func wide(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		panic(err)
	}
	return p
}

func update(message string, verify bool) {
	redrawCards()
	setText.Call(status, uintptr(unsafe.Pointer(wide(message))))
	var busy, ask uintptr
	var rows []string
	for d, peer := range peersByEdge {
		if peer != nil {
			rows = append(rows, edgeNames[d]+"  "+peer.host)
		}
	}
	setText.Call(connectedList, uintptr(unsafe.Pointer(wide(strings.Join(rows, "    ")))))
	if current != nil {
		busy = 1
	}
	if verify {
		ask = 1
	}
	for _, h := range []uintptr{connect, edit, deviceList, layoutList} {
		enable.Call(h, 1-busy)
	}
	enable.Call(listen, 1-busy)
	if len(rows) > 0 {
		enable.Call(listen, 0)
		busy = 1
	}
	enable.Call(stop, busy)
	enable.Call(confirm, ask)
	if tray != nil {
		tray.SetToolTip("TwinDesk · " + message)
		disconnectItem.SetEnabled(busy == 1)
	}
	if verify && hidden {
		showPanel()
	}
}

func start(addr string) {
	if current != nil {
		return
	}
	if addr == "" && hasPeers() {
		return
	}
	if addr != "" {
		for _, other := range peersByEdge {
			if other != nil && other.host == addr {
				update("这台电脑已连接", false)
				return
			}
		}
		if peersByEdge[direction] != nil {
			update("该方向已占用，请选择其他方向", false)
			return
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	link := &session{host: addr, direction: direction, ctx: ctx, cancel: cancel, confirm: make(chan struct{}, 1)}
	current = link
	link.position.Store(int32(direction))
	syncDiscovery()
	update("正在连接…", false)
	link.report = func(msg string, ask bool) {
		mygo.RunOnMain(func() {
			if ctx.Err() == nil && (current == link || (current == nil && peersByEdge[link.direction] == link)) {
				update(msg, ask)
			}
		})
	}
	link.latency = func(rtt time.Duration) {
		mygo.RunOnMain(func() {
			if ctx.Err() == nil && (current == link || peersByEdge[link.direction] == link) {
				update(fmt.Sprintf("网络延迟 %d ms", max(int64(1), rtt.Milliseconds())), false)
			}
		})
	}
	link.handle = receive
	if addr != "" {
		// 配对串行完成，已在线的方向各自保留独立连接。UI 状态只在主线程更新。
		link.handle = func(ctx context.Context, in <-chan event, out chan<- event) error {
			mygo.RunOnMain(func() {
				if ctx.Err() != nil || peersByEdge[link.direction] == link || current != link {
					return
				}
				peersByEdge[link.direction] = link
				current = nil
				update("已连接，可选择其他方向继续添加", false)
				syncDiscovery()
			})
			if ctx.Err() != nil {
				return nil
			}
			return control(ctx, link, in, out, func(msg string, ask bool) {
				mygo.RunOnMain(func() {
					if current == nil && peersByEdge[link.direction] == link {
						update(msg, ask)
					}
				})
			})
		}
	}
	go func() {
		err := link.run(addr)
		msg := "已断开"
		if err != nil && ctx.Err() == nil {
			msg = "连接失败，请检查地址、端口和防火墙"
			log.Print(err)
		}
		cancel()
		mygo.RunOnMain(func() {
			if current == link {
				current = nil
			}
			if peersByEdge[link.direction] == link {
				peersByEdge[link.direction] = nil
				msg = edgeNames[link.direction] + "已断开"
			}
			if current != nil {
				return
			}
			if closing {
				if hasPeers() {
					return
				}
				mygo.App.Quit()
				return
			}
			update(msg, false)
			syncDiscovery()
		})
	}()
}

func hostText() string {
	var buf [64]uint16
	user.NewProc("GetWindowTextW").Call(edit, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return strings.TrimSpace(syscall.UTF16ToString(buf[:]))
}

// 关闭和最小化都进入托盘；退出由托盘菜单显式触发。
func windowProc(hwnd, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x8001: // 另一次启动请求显示已在后台的窗口。
		showPanel()
		return 0
	case 0x2b: // WM_DRAWITEM
		if w >= cardID && w <= centerID && l != 0 {
			var item drawItem
			copyDrawItem.Call(uintptr(unsafe.Pointer(&item)), l, unsafe.Sizeof(item))
			if uintptr(item.id) == w {
				paintCard(&item)
			}
			return 1
		}
	case 0x138: // WM_CTLCOLORSTATIC
		gdi.NewProc("SetBkColor").Call(w, canvasColor)
		setColor.Call(w, inkColor)
		return solid(w, canvasColor)
	case 0x233: // WM_DROPFILES
		dropFile(w)
		return 0
	case 0x201: // WM_LBUTTONDOWN
		beginDrag()
	case 0x202: // WM_LBUTTONUP
		if dragging.valid() {
			finishDrag()
		}
	case 0x215: // WM_CAPTURECHANGED
		dragging = -1
	case 0x10: // WM_CLOSE
		if tray == nil {
			quit()
		} else {
			hidePanel()
		}
		return 0
	case 0x112: // WM_SYSCOMMAND / SC_MINIMIZE
		if w&0xfff0 == 0xf020 && tray != nil {
			hidePanel()
			return 0
		}
	case 0x111: // WM_COMMAND 的高位是通知类型，低位是控件编号。
		switch w {
		case deviceID | cbSelectionChanged<<16:
			selectDevice()
		case layoutID | cbSelectionChanged<<16:
			selectDirection()
		case connectID:
			addr := hostText()
			ip := net.ParseIP(addr)
			if ip.To4() == nil || ip.IsUnspecified() {
				update("请输入有效的 IPv4 地址", false)
				return 0
			}
			start(addr)
		case listenID:
			start("")
		case confirmID:
			allowed, _, _ := user.NewProc("IsWindowEnabled").Call(confirm)
			if current != nil && allowed != 0 {
				enable.Call(confirm, 0)
				select {
				case current.confirm <- struct{}{}:
				default:
				}
			}
		case stopID:
			if current != nil {
				current.cancel()
			} else if peer := peersByEdge[direction]; peer != nil {
				peer.cancel()
			} else {
				update("请选择要断开的方向", false)
			}
		}
		return 0
	}
	result, _, _ := defaultProc.Call(hwnd, msg, w, l)
	return result
}

func view() {
	previous, _, _ := user.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(wide("TwinDeskPanelV4"))), 0)
	if previous != 0 {
		user.NewProc("PostMessageW").Call(previous, 0x8001, 0, 0)
		mygo.App.Quit()
		return
	}
	canvas, _, _ := gdi.NewProc("CreateSolidBrush").Call(canvasColor)
	instance, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	arrow, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	class := struct {
		style                         uint32
		proc                          uintptr
		classExtra, windowExtra       int32
		instance, icon, cursor, brush uintptr
		menu, name                    *uint16
	}{proc: syscall.NewCallback(windowProc), instance: instance, cursor: arrow, brush: canvas, name: wide("TwinDeskPanelV4")}
	atom, _, err := user.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&class)))
	if atom == 0 {
		log.Fatal(err)
	}
	dpi, _, _ := user.NewProc("GetDpiForSystem").Call()
	windowDPI = dpi
	scale := func(v uintptr) uintptr { return v * dpi / 96 }
	const style = 0xca0000 // caption, system menu, minimize
	rect := [4]int32{0, 0, int32(scale(894)), int32(scale(476))}
	user.NewProc("AdjustWindowRectExForDpi").Call(uintptr(unsafe.Pointer(&rect)), style, 0, 0, dpi)
	window, _, err = create.Call(0, atom, uintptr(unsafe.Pointer(wide("TwinDesk   ·   跨机键鼠"))), style, 0x80000000, 0x80000000, uintptr(rect[2]-rect[0]), uintptr(rect[3]-rect[1]), 0, 0, instance, 0)
	if window == 0 {
		log.Fatal(err)
	}
	font, _, _ := syscall.NewLazyDLL("gdi32.dll").NewProc("CreateFontW").Call(0-scale(15), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Microsoft YaHei UI"))))
	regularFont = font
	titleFont, _, _ = gdi.NewProc("CreateFontW").Call(0-scale(18), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Microsoft YaHei UI"))))
	add := func(kind, label string, id, flags, x, y, width, height uintptr) uintptr {
		h, _, err := create.Call(0, uintptr(unsafe.Pointer(wide(kind))), uintptr(unsafe.Pointer(wide(label))), 0x50000000|flags, scale(x), scale(y), scale(width), scale(height), window, id, instance, 0)
		if h == 0 {
			log.Fatal(err)
		}
		user.NewProc("SendMessageW").Call(h, 0x30, font, 1)
		return h
	}
	add("STATIC", "本机 IPv4    "+addresses(), 0, 0, 20, 16, 402, 42)
	// CBS_DROPDOWNLIST 仅允许选项选择，IPv4 编辑框独立保留手动输入能力。
	const comboStyle = 0x210003
	add("STATIC", "局域网设备", 0, 0, 20, 64, 106, 24)
	deviceList = add("COMBOBOX", "", deviceID, comboStyle, 134, 60, 288, 190)
	add("STATIC", "对端 IPv4", 0, 0, 20, 107, 106, 24)
	edit = add("EDIT", "", 0, 0x810080, 134, 103, 164, 28)
	connect = add("BUTTON", "主控连接", connectID, 1, 308, 101, 114, 32)
	add("STATIC", "对端位置", 0, 0, 20, 151, 106, 24)
	layoutList = add("COMBOBOX", "", layoutID, comboStyle, 134, 147, 288, 160)
	for _, name := range edgeNames {
		addChoice(layoutList, "主控机的"+name)
	}
	direction = loadLayout()
	sendMessage.Call(layoutList, cbSetCurSel, uintptr(direction), 0)
	listen = add("BUTTON", "作为被控机等待连接", listenID, 0, 20, 190, 402, 35)
	status = add("STATIC", "", 0, 0, 20, 242, 402, 26)
	confirm = add("BUTTON", "校验码一致，连接并记住设备", confirmID, 0, 20, 275, 278, 35)
	stop = add("BUTTON", "断开所选", stopID, 0, 308, 275, 114, 35)
	add("STATIC", "移向对端所在的屏幕边缘切换，按 F12 返回。", 0, 0, 20, 334, 402, 24)
	connectedList = add("STATIC", "", 0, 0, 20, 402, 402, 65)
	header := add("STATIC", "屏幕排列", 0, 0, 460, 20, 390, 28)
	sendMessage.Call(header, 0x30, titleFont, 1)
	add("STATIC", "点击选择方向，拖动已连接的电脑可交换位置。", 0, 0, 460, 56, 418, 30)
	// 禁用子窗口本身的鼠标命中，让父窗口统一处理拖放和捕获丢失。
	const cardStyle = 0x0800000d
	for i, pos := range [4][2]uintptr{{746, 218}, {448, 218}, {597, 316}, {597, 120}} {
		screenCards[i] = add("STATIC", "", cardID+uintptr(i), cardStyle, pos[0], pos[1], 140, 70)
	}
	centerCard = add("STATIC", "本机", centerID, cardStyle, 597, 218, 140, 70)
	initTray()
	go checkRelease(false)
	shell.NewProc("DragAcceptFiles").Call(window, 1)
	add("STATIC", "拖入文件发送至所选设备 · 右键托盘开启剪贴板同步", 0, 0, 452, 416, 430, 45)
	if tray != nil {
		add("STATIC", "关闭窗口收至托盘，右键托盘图标可退出。", 0, 0, 20, 368, 402, 24)
	}
	update("准备连接", false)
	syncDiscovery()
	if tray != nil && mygo.App.WasOpenedAtLogin() {
		hidePanel()
		return
	}
	user.NewProc("ShowWindow").Call(window, 5)
	user.NewProc("SetFocus").Call(edit)
	debug.FreeOSMemory()
}

func main() {
	// 约束 Go 堆增长，Windows 系统控件和 DLL 的内存由系统管理。
	debug.SetMemoryLimit(16 << 20)
	mygo.App.WhenReady(view)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
