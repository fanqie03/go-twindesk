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
	wholeID
	resetID
	identifyID
	smallerID
	fitID
	largerID
)

func wide(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		panic(err)
	}
	return p
}

func update(message string, verify bool) {
	refreshBoard()
	setText.Call(status, uintptr(unsafe.Pointer(wide(message))))
	var busy, ask uintptr
	var rows []string
	for d, peer := range peersByEdge {
		if peer != nil {
			label := edgeNames[d] + "（兼容）"
			if r := routeFor(edge(d)); r != nil {
				label = edgeNames[r.paths[0].side]
				if !singlePeer() {
					label = fmt.Sprintf("对端 %d · %s", d+1, label)
				}
			} else if peer.displays.Load() != nil {
				label = "等待排列"
			}
			if offline(edge(d)) {
				label = "离线"
			}
			if edge(d) == direction {
				label = "● " + label
			}
			rows = append(rows, label+"  "+peer.host)
		}
	}
	setText.Call(connectedList, uintptr(unsafe.Pointer(wide(strings.Join(rows, "\r\n")))))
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
			update("请选择空闲位置添加设备", false)
			return
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	link := &session{host: addr, direction: direction, ctx: ctx, cancel: cancel, confirm: make(chan struct{}, 1)}
	current = link
	link.position.Store(int32(direction))
	link.onScreens = screenNotification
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
				syncSlots()
				rebuildBoard()
				if link.displays.Load() == nil {
					update("兼容模式 · 选中设备后按 Ctrl + 方向键换边", false)
				} else {
					update("已连接，可拖动对端调整排列", false)
				}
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
				msg = link.host + " 已断开"
				syncSlots()
				rebuildBoard()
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
		if l != 0 {
			var item drawItem
			copyDrawItem.Call(uintptr(unsafe.Pointer(&item)), l, unsafe.Sizeof(item))
			switch item.id {
			case boardID:
				paintBoard(&item)
			case connectID, listenID, confirmID, stopID:
				paintActionButton(&item)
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
	case 0x7e, 0x2e0, 0x1a: // 分辨率、DPI 或系统显示设置变化
		invalidateScreens()
		if boardWindow != 0 {
			rebuildBoard()
		}
	case 0x113:
		if w == identifyID {
			clearMarkers()
			return 0
		}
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
		case smallerID:
			zoomBoard(-25)
		case fitID:
			zoomBoard(0)
		case largerID:
			zoomBoard(25)
		case identifyID:
			identifyLocal()
		case resetID:
			placeSelected(direction)
		case wholeID:
			if r := routeFor(direction); r != nil && singlePeer() {
				commitBoard(newRoute(r.local, r.remote, r.offset, !r.whole))
			}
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
	rect := [4]int32{0, 0, int32(scale(1110)), int32(scale(690))}
	user.NewProc("AdjustWindowRectExForDpi").Call(uintptr(unsafe.Pointer(&rect)), style, 0, 0, dpi)
	window, _, err = create.Call(0, atom, uintptr(unsafe.Pointer(wide("TwinDesk   ·   跨机键鼠"))), style, 0x80000000, 0x80000000, uintptr(rect[2]-rect[0]), uintptr(rect[3]-rect[1]), 0, 0, instance, 0)
	if window == 0 {
		log.Fatal(err)
	}
	font, _, _ := syscall.NewLazyDLL("gdi32.dll").NewProc("CreateFontW").Call(0-scale(15), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Microsoft YaHei UI"))))
	regularFont = font
	titleFont, _, _ = gdi.NewProc("CreateFontW").Call(0-scale(18), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Microsoft YaHei UI"))))
	brandFont, _, _ = gdi.NewProc("CreateFontW").Call(0-scale(27), 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Microsoft YaHei UI"))))
	add := func(kind, label string, id, flags, x, y, width, height uintptr) uintptr {
		h, _, err := create.Call(0, uintptr(unsafe.Pointer(wide(kind))), uintptr(unsafe.Pointer(wide(label))), 0x50000000|flags, scale(x), scale(y), scale(width), scale(height), window, id, instance, 0)
		if h == 0 {
			log.Fatal(err)
		}
		user.NewProc("SendMessageW").Call(h, 0x30, font, 1)
		return h
	}
	brand := add("STATIC", "TwinDesk", 0, 0, 24, 18, 250, 40)
	sendMessage.Call(brand, 0x30, brandFont, 1)
	add("STATIC", "局域网键鼠共享 · 设备连接与屏幕排列", 0, 0, 24, 60, 430, 24)
	add("STATIC", "本机 IPv4    "+addresses(), 0, 0, 24, 88, 430, 24)
	// CBS_DROPDOWNLIST 仅允许选项选择，IPv4 编辑框独立保留手动输入能力。
	const comboStyle = 0x210003
	section := add("STATIC", "连接设备", 0, 0, 24, 126, 420, 30)
	sendMessage.Call(section, 0x30, titleFont, 1)
	add("STATIC", "局域网设备", 0, 0, 24, 166, 100, 26)
	deviceList = add("COMBOBOX", "", deviceID, comboStyle, 132, 162, 318, 190)
	add("STATIC", "对端 IPv4", 0, 0, 24, 210, 100, 26)
	edit = add("EDIT", "", 0, 0x810080, 132, 206, 176, 32)
	connect = add("BUTTON", "连接电脑", connectID, 0xB, 318, 204, 132, 36)
	add("STATIC", "设备位置", 0, 0, 24, 252, 100, 26)
	layoutList = add("COMBOBOX", "", layoutID, comboStyle, 132, 248, 318, 170)
	direction = loadLayout()
	syncSlots()
	listen = add("BUTTON", "作为被控设备等待连接", listenID, 0xB, 24, 294, 426, 44)
	status = add("STATIC", "准备就绪 · 选择电脑后连接", 0, 0, 24, 350, 426, 42)
	confirm = add("BUTTON", "校验码一致，连接并记住设备", confirmID, 0xB, 24, 402, 280, 40)
	stop = add("BUTTON", "断开所选", stopID, 0, 318, 402, 132, 40)
	add("STATIC", "跨屏：移向目标屏幕边缘  ·  F12 返回本机", 0, 0, 24, 452, 426, 26)
	peersHeader := add("STATIC", "已连接设备", 0, 0, 24, 506, 426, 26)
	sendMessage.Call(peersHeader, 0x30, titleFont, 1)
	connectedList = add("STATIC", "", 0, 0, 24, 538, 426, 74)
	add("STATIC", "拖入文件发送 · 托盘菜单可管理剪贴板同步", 0, 0, 24, 630, 426, 30)
	header := add("STATIC", "屏幕排列", 0, 0, 482, 24, 200, 30)
	sendMessage.Call(header, 0x30, titleFont, 1)
	add("BUTTON", "−", smallerID, 0, 722, 20, 38, 32)
	add("BUTTON", "适应", fitID, 0, 766, 20, 74, 32)
	add("BUTTON", "＋", largerID, 0, 846, 20, 38, 32)
	add("BUTTON", "识别本机", identifyID, 0, 892, 20, 118, 32)
	add("STATIC", "拖动设备卡片调整相邻关系；亮线表示可跨屏区段。", 0, 0, 482, 62, 530, 26)
	boardLocal = windowsScreens()
	boardWindow = add("BUTTON", "屏幕排列", boardID, 0x1000b, 482, 102, 528, 420)
	subclassDLL.NewProc("SetWindowSubclass").Call(boardWindow, boardCallback, 1, 0)
	wholeButton = add("BUTTON", "整边缩放（单台对端）", wholeID, 2, 482, 536, 250, 36)
	resetButton = add("BUTTON", "重置所选位置", resetID, 0, 746, 536, 142, 36)
	add("STATIC", "方向键微调  ·  Ctrl + 方向键换边  ·  Esc 取消拖动", 0, 0, 482, 584, 528, 28)
	rebuildBoard()
	initTray()
	go checkRelease(false)
	shell.NewProc("DragAcceptFiles").Call(window, 1)
	if tray != nil {
		add("STATIC", "关闭窗口收至托盘；从托盘菜单退出。", 0, 0, 24, 662, 426, 24)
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
