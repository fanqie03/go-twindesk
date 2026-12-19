//go:build windows

package main

import (
	"net"
	"strings"
	"syscall"
	"unsafe"
)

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
			case logoID:
				paintBrandMark(&item)
			case connectID, listenID, confirmID, stopID, clipID, fileID:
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
		case clipID:
			// 开关始终可点，但同步对象只能是所选设备，没选就先提示，避免看起来点了没反应。
			if selectedPeer() == nil {
				update("先在左侧选择要同步的电脑", false)
				return 0
			}
			if toggleClipboard(selectedPeer) {
				update("剪贴板同步已开启 · 只同步当前选中设备", false)
			} else {
				update("剪贴板同步已关闭", false)
			}
		case fileID:
			if peer := selectedPeer(); peer != nil {
				chooseFile(peer)
			} else {
				update("请先选择设备", false)
			}
		}
		return 0
	}
	result, _, _ := defaultProc.Call(hwnd, msg, w, l)
	return result
}
