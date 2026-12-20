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
		var canvas ui.Element
		canvas = ui.Box().Style(s.Width(s.Fill), s.Height(350), s.Radius(14), s.Background(s.Palette.Background)).Draw(func(paint *ui.Painter, box ui.Rect) {
			paintWindowsArrangement(paint, box)
		}).OnPointer(func(ev ui.PointerEvent) {
			pos := point{int32(ev.X), int32(ev.Y)}
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button == 0 {
					beginMyGoBoardDrag(pos)
				}
			case ui.PointerMove:
				if dragging.valid() {
					dragMyGoBoardTo(pos)
					canvas.Repaint()
				}
			case ui.PointerRelease, ui.PointerCancel:
				if dragging.valid() {
					if ev.Kind == ui.PointerRelease && preview != nil {
						commitBoard(preview)
					}
					dragging, preview = -1, nil
					canvas.Repaint()
				}
			}
		})
		ui.Text(p.connected.Get).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		ui.Text(fmt.Sprintf("当前设备位置：%s。拖动对端屏幕可调整排列；方向按钮也可直接定位。", edgeNames[direction])).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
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

// MyGo 画布以 DIP 绘制完整显示器拓扑；拖动只更新 route 预览，松开后复用原有校验和持久化。
func paintWindowsArrangement(p *ui.Painter, box ui.Rect) {
	local := windowsScreens()
	all := append(screens(nil), local...)
	for i := range peersByEdge {
		if r := routeFor(edge(i)); r != nil {
			all = r.appendTo(all)
		}
	}
	if current != nil && current.host == "" && len(local) > 0 {
		remote := screens{{ID: 0xfffffff0, W: local[0].W, H: local[0].H, Scale: local[0].Scale}}
		off, _ := snap(local, remote, nil, centered(local, remote, direction))
		all = newRoute(&local, &remote, off, false).appendTo(all)
	}
	if len(all) == 0 {
		return
	}
	boardView = fit(all, int32(box.W), int32(box.H), 30)
	if dragging.valid() {
		boardView.origin = boardView.origin.add(boardPan)
	}
	drawn := append(screens(nil), local...)
	for i := range peersByEdge {
		if r := routeFor(edge(i)); r != nil {
			if edge(i) == dragging && preview != nil {
				drawn = preview.appendTo(drawn)
			} else {
				drawn = r.appendTo(drawn)
			}
		}
	}
	if current != nil && current.host == "" && len(local) > 0 {
		remote := screens{{ID: 0xfffffff0, W: local[0].W, H: local[0].H, Scale: local[0].Scale}}
		off, _ := snap(local, remote, nil, centered(local, remote, direction))
		drawn = newRoute(&local, &remote, off, false).appendTo(drawn)
	}
	for i, m := range drawn {
		a := boardView.project(m.origin())
		b := boardView.project(point{m.X + m.W, m.Y + m.H})
		r := ui.Rect{X: box.X + float32(a.x), Y: box.Y + float32(a.y), W: max(28, float32(b.x-a.x)), H: max(24, float32(b.y-a.y))}
		color := s.Palette.Surface
		if i < len(local) {
			color = s.Palette.Accent.Alpha(0.24)
		}
		p.Fill(r, color, 8)
		p.Border(r, s.Palette.Border, 1, 8)
		label := "本机显示器"
		if i >= len(local) {
			label = "对端显示器"
		}
		text := p.ShapeText(label, s.FontSize(13), r.W-12)
		p.Text(text, r.X+(r.W-text.Width)/2, r.Y+(r.H-text.Height)/2, s.Palette.Text)
	}
}

func beginMyGoBoardDrag(pos point) {
	if current != nil || controlling.Load() {
		return
	}
	for i := range peersByEdge {
		d := edge(i)
		r := routeFor(d)
		if r == nil || offline(d) {
			continue
		}
		world := boardView.delta(pos.sub(boardView.origin))
		if _, ok := (*r.remote).at(world.sub(r.offset)); ok {
			direction, dragging, dragOrigin, preview = d, d, pos, r
			boardPan = point{}
			update("已选中  ·  "+peersByEdge[d].host, false)
			return
		}
	}
}

func dragMyGoBoardTo(pos point) {
	r := routeFor(dragging)
	if r == nil {
		return
	}
	want := r.offset.add(boardView.delta(pos.sub(dragOrigin)))
	preview = r.shifted(want, occupiedExcept(dragging))
}
