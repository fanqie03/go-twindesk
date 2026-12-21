package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 装了 Hyper-V、WSL、Docker 的机器常有三四个私网地址：默认出口地址排在最前，
// 其余按接口顺序接在后面，由面板的多行只读编辑框自然换行显示。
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
	// 对端要输入的是同一网段能到达的那个地址，不能交给接口枚举顺序碰运气。
	if primary := outbound(); primary != "" {
		for i, ip := range ips {
			if ip == primary {
				copy(ips[1:i+1], ips[0:i])
				ips[0] = primary
				break
			}
		}
	}
	return strings.Join(ips, "   ")
}

// outbound 取默认路由使用的本机地址。UDP 拨号只查路由表，不会真的发包。
func outbound() string {
	conn, err := net.Dial("udp4", "223.5.5.5:53")
	if err != nil {
		return ""
	}
	defer conn.Close()
	if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		return addr.IP.String()
	}
	return ""
}

var (
	create                                               = user.NewProc("CreateWindowExW")
	setText                                              = user.NewProc("SetWindowTextW")
	enable                                               = user.NewProc("EnableWindow")
	defaultProc                                          = user.NewProc("DefWindowProcW")
	window, edit, status, connect, listen, confirm, stop uintptr
	deviceList, layoutList                               uintptr
	clipButton, fileButton                               uintptr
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
	clipID
	fileID
	logoID
	localIPID
)

func wide(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		panic(err)
	}
	return p
}

func update(message string, verify bool) {
	if mainPanelWindow != nil {
		updateDesktopPanel(message, verify)
		if tray != nil {
			tray.SetToolTip("TwinDesk · " + message)
			disconnectItem.SetEnabled(current != nil || hasPeers())
		}
		if verify && hidden.Load() {
			showPanel()
		}
		return
	}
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
	syncShareButtons()
	if tray != nil {
		tray.SetToolTip("TwinDesk · " + message)
		disconnectItem.SetEnabled(busy == 1)
	}
	if verify && hidden.Load() {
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
	// RunOnMain 会等待界面线程；读包和低级钩子都不能等窗口重绘或托盘响应。
	post := mygo.RunOnMain
	if mainPanelWindow != nil {
		post = ui.Current().Post
	}
	var latencyQueued atomic.Bool
	link.latency = func(rtt time.Duration) {
		if panelInactive() || !latencyQueued.CompareAndSwap(false, true) {
			return
		}
		post(func() {
			defer latencyQueued.Store(false)
			if panelInactive() || ctx.Err() != nil || (current != nil && current != link) {
				return
			}
			if current != link && peersByEdge[link.direction] != link {
				return
			}
			message := fmt.Sprintf("网络延迟 %d ms", max(int64(1), rtt.Milliseconds()))
			if mainPanelWindow != nil {
				mainPanel.status.Set(message)
			} else {
				setText.Call(status, uintptr(unsafe.Pointer(wide(message))))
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
				post(func() {
					if ctx.Err() == nil && current == nil && peersByEdge[link.direction] == link {
						// 跨屏只改变控制状态，无需重建连接列表、菜单和排列画布。
						if mainPanelWindow == nil {
							update(msg, ask)
							return
						}
						mainPanel.status.Set(msg)
						if tray != nil {
							tray.SetToolTip("TwinDesk · " + msg)
						}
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
