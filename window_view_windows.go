//go:build windows

package main

import (
	"log"
	"runtime/debug"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
)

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
	rect := [4]int32{0, 0, int32(scale(1110)), int32(scale(752))}
	user.NewProc("AdjustWindowRectExForDpi").Call(uintptr(unsafe.Pointer(&rect)), style, 0, 0, dpi)
	window, _, err = create.Call(0, atom, uintptr(unsafe.Pointer(wide("TwinDesk   ·   跨机键鼠"))), style, 0x80000000, 0x80000000, uintptr(rect[2]-rect[0]), uintptr(rect[3]-rect[1]), 0, 0, instance, 0)
	if window == 0 {
		log.Fatal(err)
	}
	applyWindowIcon(window)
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
	// 品牌图形由 WM_DRAWITEM 自绘（logoID），与 Android 头部和托盘图标共用一套形状。
	add("STATIC", "", logoID, 0xD, 20, 10, 48, 48)
	brand := add("STATIC", "TwinDesk", 0, 0, 82, 18, 250, 40)
	sendMessage.Call(brand, 0x30, brandFont, 1)
	add("STATIC", "局域网键鼠共享 · 设备连接与屏幕排列", 0, 0, 24, 60, 430, 24)
	// 地址可能有多条（物理网卡 + Hyper-V/WSL/Docker 虚拟网卡），用多行只读编辑框：
	// 自动换行、超出可滚动，还能选中单个地址直接复制给对端。标签沿用表单的左侧列。
	add("STATIC", "本机 IPv4", 0, 0, 24, 86, 100, 24)
	add("EDIT", addresses(), localIPID, 0x800|0x4|0x40, 132, 84, 322, 40)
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
	// 共享入口直接摆在面板上，与托盘菜单共用状态：剪贴板同步的开关状态写在按钮文字里，
	// 开启时按钮用品牌色高亮，不再需要用户去托盘菜单里找。
	sharing := add("STATIC", "共享", 0, 0, 24, 622, 426, 26)
	sendMessage.Call(sharing, 0x30, titleFont, 1)
	clipButton = add("BUTTON", "○ 剪贴板同步：已关闭", clipID, 0xB, 24, 652, 206, 34)
	fileButton = add("BUTTON", "发送文件…", fileID, 0xB, 238, 652, 212, 34)
	enable.Call(clipButton, 0)
	enable.Call(fileButton, 0)
	add("STATIC", "只发往所选设备：剪贴板 8 MiB，文件 512 MiB。", 0, 0, 24, 690, 426, 24)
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
		add("STATIC", "关闭窗口收至托盘；从托盘菜单退出。", 0, 0, 24, 714, 426, 24)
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
