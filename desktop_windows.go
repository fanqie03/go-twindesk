//go:build windows

package main

import (
	"context"
	"fmt"
	"net"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func init() {
	hasReceiver = true
	desktopUI = true
	desktopPosition = true
	startDesktop = startWindowsDiscovery
	controllerControls = windowsControllerControls
	desktopConnect = windowsPanelConnect
	desktopDisconnect = windowsPanelDisconnect
	desktopConfirm = windowsPanelConfirm
	desktopShare = windowsPanelShare
	desktopSendFile = windowsPanelSendFile
	desktopPositionChanged = windowsPanelPosition
	desktopBoard = windowsDesktopBoard
	desktopWindowReady = windowsPanelReady
	desktopWindowClose = windowsPanelClose
	desktopQuit = disconnect
}

func windowsPanelClose(e *mygo.CloseEvent) {
	if tray != nil && !closing {
		e.PreventDefault()
		hidePanel()
	}
}

func windowsPanelReady(p *panel) {
	direction = loadLayout()
	p.position.Set(edgeNames[direction])
	syncSlots()
	initTray()
	update("准备连接", false)
}

func startWindowsDiscovery(p *panel) {
	direction = loadLayout()
	p.position.Set(edgeNames[direction])
	socket, err := net.ListenUDP("udp4", &net.UDPAddr{Port: port})
	if err != nil {
		p.status.Set("自动发现不可用；仍可手动输入 IPv4")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { cancel(); socket.Close() })
	go func() {
		err := discover(socket, func(list []peer) {
			var labels []string
			for _, item := range list {
				labels = append(labels, item.name+"   ·   "+item.ip.String())
			}
			mygo.RunOnMain(func() {
				if ctx.Err() == nil {
					p.nearby.Set(strings.Join(labels, "\n"))
				}
			})
		})
		if err != nil && ctx.Err() == nil {
			mygo.RunOnMain(func() { p.status.Set("局域网发现已停止，可手动输入 IPv4") })
		}
	}()
}

func windowsControllerControls(p *panel) {
	ui.Text("局域网设备").Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
	ui.Select(p.selectedNearby, func() []string {
		list := p.nearby.Get()
		if list == "" {
			return []string{"正在查找等待连接的电脑…"}
		}
		return strings.Split(list, "\n")
	}).Style(s.Width(s.Fill))
	ui.Watch(p.selectedNearby.Get, func(value, _ string) {
		if i := strings.LastIndex(value, "   ·   "); i >= 0 {
			p.host.Set(value[i+len("   ·   "):])
		}
	})
}

func windowsPanelPosition(p *panel, label string) {
	for i, name := range edgeNames {
		if label == name {
			direction = edge(i)
			break
		}
	}
	syncSlots()
	if err := saveLayout(direction); err != nil {
		p.status.Set("位置已生效，保存失败")
	}
	refreshWindowsPanel(p)
}

func windowsPanelConnect(p *panel, addr string) {
	windowsPanelPosition(p, p.position.Get())
	start(addr)
}

func windowsPanelDisconnect(p *panel) {
	if current != nil {
		current.cancel()
		return
	}
	if peer := peersByEdge[direction]; peer != nil {
		peer.cancel()
		return
	}
	p.status.Set("请选择要断开的方向")
}

func windowsPanelConfirm(p *panel) {
	if current == nil || !p.verify.Get() {
		return
	}
	p.verify.Set(false)
	select {
	case current.confirm <- struct{}{}:
	default:
	}
}

func windowsPanelShare(p *panel) {
	if selectedPeer() == nil {
		p.status.Set("请先选择已连接设备")
		return
	}
	if toggleClipboard(selectedPeer) {
		p.clipOn.Set(true)
	} else {
		p.clipOn.Set(false)
	}
	update("剪贴板同步状态已更新", false)
}

func windowsPanelSendFile(p *panel) {
	if peer := selectedPeer(); peer != nil {
		chooseFile(peer)
	} else {
		p.status.Set("请先选择已连接设备")
	}
}

func refreshWindowsPanel(p *panel) {
	if p == nil {
		return
	}
	var rows []string
	for i, peer := range peersByEdge {
		if peer == nil {
			continue
		}
		label := edgeNames[i] + " · " + peer.host
		if offline(edge(i)) {
			label = "离线 · " + peer.host
		}
		rows = append(rows, label)
	}
	if len(rows) == 0 {
		rows = []string{"暂无已连接设备"}
	}
	p.connected.Set(strings.Join(rows, "\n"))
	p.sessionActive.Set(current != nil || hasPeers())
	p.busy.Set(false)
	p.fileReady.Set(selectedPeer() != nil)
	p.clipOn.Set(clipEnabled.Load())
	if clipEnabled.Load() {
		p.clipLabel.Set("● 剪贴板同步：已开启")
	} else {
		p.clipLabel.Set("○ 剪贴板同步：已关闭")
	}
}

func updateDesktopPanel(message string, verify bool) {
	p := mainPanel
	if p == nil {
		return
	}
	p.status.Set(message)
	p.verify.Set(verify)
	refreshWindowsPanel(p)
}

func windowsDesktopBoard(p *panel) {
	card := s.Of(s.Width(s.Fill), s.Grow(1), s.Padding(24), s.Gap(16), s.Radius(18), s.Background(s.Palette.Surface))
	ui.Column().Style(card).Children(func() {
		ui.Text("本机显示器与对端位置").Style(s.FontSize(18), s.FontWeight(s.Bold))
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Gap(18), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(240), s.Height(170), s.Radius(12), s.Background(s.Palette.Background)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
					ui.Text("本机屏幕").Style(s.FontSize(18), s.FontWeight(s.Bold))
					ui.Text(addresses()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})
			ui.Text("⟷").Style(s.FontSize(26), s.TextColor(s.Palette.Accent))
			ui.Box().Style(s.Width(240), s.Height(170), s.Radius(12), s.Background(s.Palette.Background)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
					ui.Text(func() string {
						if peer := peersByEdge[direction]; peer != nil {
							return peer.host
						}
						return "等待连接"
					}).Style(s.FontSize(18), s.FontWeight(s.Bold))
					ui.Text("当前所选位置").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				})
			})
		})
		ui.Text(p.connected.Get).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		ui.Text(fmt.Sprintf("当前设备位置：%s。使用方向按钮把所选对端移到对应屏幕边。", edgeNames[direction])).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			for _, choice := range []struct {
				label string
				side  edge
			}{{"← 左侧", left}, {"↑ 上方", top}, {"↓ 下方", bottom}, {"右侧 →", right}} {
				item := choice
				ui.Button(item.label).OnClick(func() {
					if routeFor(direction) != nil {
						placeSelected(item.side)
					} else {
						p.position.Set(edgeNames[item.side])
					}
				})
			}
		})
	})
}
