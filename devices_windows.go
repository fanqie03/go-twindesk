package main

import (
	"errors"
	"net"
	"strings"
	"unsafe"

	"github.com/egoist/mygo"
)

const (
	cbAddString        = 0x143
	cbGetCurSel        = 0x147
	cbResetContent     = 0x14b
	cbSetCurSel        = 0x14e
	cbSelectionChanged = 1
)

var (
	sendMessage = user.NewProc("SendMessageW")
	scanner     *net.UDPConn
	devices     []peer
	direction   edge
)

func addChoice(combo uintptr, label string) {
	sendMessage.Call(combo, cbAddString, 0, uintptr(unsafe.Pointer(wide(label))))
}

// 刷新时保留手动填写的地址。下拉列表第一项始终是提示文本。
func showDevices(list []peer, hint string) {
	if mainPanelWindow != nil {
		labels := make([]string, 0, len(list))
		for _, item := range list {
			labels = append(labels, item.name+"   ·   "+item.ip.String())
		}
		mainPanel.nearby.Set(strings.Join(labels, "\n"))
		return
	}
	devices = list
	sendMessage.Call(deviceList, cbResetContent, 0, 0)
	addChoice(deviceList, hint)
	selected := 0
	addr := hostText()
	for i, p := range list {
		addChoice(deviceList, p.name+"   ·   "+p.ip.String())
		if p.ip.String() == addr {
			selected = i + 1
		}
	}
	sendMessage.Call(deviceList, cbSetCurSel, uintptr(selected), 0)
}

func discoveryFailed(message string) {
	showDevices(nil, message)
	if mainPanelWindow != nil {
		mainPanel.status.Set(message)
	}
}

func stopDiscovery() {
	if scanner != nil {
		scanner.Close()
		scanner = nil
	}
}

// 两种窗口共用发现套接字。停止时先关闭旧套接字，迟到的回调按套接字身份丢弃。
func syncDiscovery() {
	if current != nil || panelInactive() || closing {
		if scanner != nil {
			stopDiscovery()
			showDevices(nil, "发现已暂停")
		}
		return
	}
	if scanner != nil {
		return
	}
	socket, err := net.ListenUDP("udp4", &net.UDPAddr{Port: port})
	if err != nil {
		discoveryFailed("发现不可用，请手动输入 IPv4")
		return
	}
	scanner = socket
	showDevices(nil, "正在查找等待连接的电脑…")
	go func() {
		err := discover(socket, func(list []peer) {
			mygo.RunOnMain(func() {
				if scanner != socket {
					return
				}
				hint := "选择电脑以填入地址"
				if len(list) == 0 {
					hint = "正在查找等待连接的电脑…"
				}
				showDevices(list, hint)
			})
		})
		if err != nil && !errors.Is(err, net.ErrClosed) {
			mygo.RunOnMain(func() {
				if scanner != socket {
					return
				}
				stopDiscovery()
				discoveryFailed("发现已停止，请手动输入 IPv4")
			})
		}
	}()
}

func selectDevice() {
	idx, _, _ := sendMessage.Call(deviceList, cbGetCurSel, 0, 0)
	if idx > 0 && idx <= uintptr(len(devices)) {
		setText.Call(edit, uintptr(unsafe.Pointer(wide(devices[idx-1].ip.String()))))
	}
}

func selectDirection() {
	idx, _, _ := sendMessage.Call(layoutList, cbGetCurSel, 0, 0)
	if !edge(idx).valid() || current != nil {
		return
	}
	direction = edge(idx)
	if err := saveLayout(direction); err != nil {
		update("方向已生效，保存设置失败", false)
		return
	}
	if peer := peersByEdge[direction]; peer != nil {
		update("已选中  ·  "+peer.host, false)
		user.NewProc("SetFocus").Call(boardWindow)
	} else {
		update("初始位置  ·  "+edgeNames[direction], false)
	}
}

// 四个旧方向保留为连接槽位，拖动仅改变几何位置，不交换网络队列。
func syncSlots() {
	sendMessage.Call(layoutList, cbResetContent, 0, 0)
	for i, name := range edgeNames {
		label := "添加到本机" + name
		if peer := peersByEdge[i]; peer != nil {
			label = peer.host
		}
		addChoice(layoutList, label)
	}
	sendMessage.Call(layoutList, cbSetCurSel, uintptr(direction), 0)
}
