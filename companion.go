//go:build android || linux || windows

package main

import (
	"context"
	"fmt"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"log"
	"net"
	"strings"
	"time"
)

// Android 手机、平板和 TV 共用前台触控板。只在双方核对校验码以后才创建输入队列。
type panel struct {
	host, text, status    *ui.Signal[string]
	localAddress          *ui.Signal[string]
	nearby                *ui.Signal[string]
	selectedNearby        *ui.Signal[string]
	position              *ui.Signal[string]
	connected             *ui.Signal[string]
	clipLabel             *ui.Signal[string]
	clipOn                *ui.Signal[bool]
	fileReady             *ui.Signal[bool]
	localAddressRequested bool
	busy, verify, ready   *ui.Signal[bool]
	connecting            *ui.Signal[bool]
	sessionActive         *ui.Signal[bool]
	link                  *session
	queue                 chan<- event
}

func (p *panel) start(addr string, handler func(context.Context, <-chan event, chan<- event) error) {
	p.startConfigured(addr, handler, nil)
}
func (p *panel) startConfigured(addr string, handler func(context.Context, <-chan event, chan<- event) error, configure func(*session)) {
	if p.link != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	link := &session{ctx: ctx, cancel: cancel, handle: handler, confirm: make(chan struct{}, 1)}
	p.link = link
	if configure != nil {
		configure(link)
	}
	if desktopUI {
		p.sessionActive.Set(true)
	} else {
		p.busy.Set(true)
	}
	p.connecting.Set(true)
	p.status.Set("正在连接…")
	link.report = func(msg string, ask bool) {
		mygo.RunOnMain(func() {
			if p.link == link && ctx.Err() == nil {
				p.status.Set(msg)
				p.verify.Set(ask)
			}
		})
	}
	link.latency = func(rtt time.Duration) {
		mygo.RunOnMain(func() {
			if p.link == link && ctx.Err() == nil && p.busy.Get() {
				p.status.Set(fmt.Sprintf("已连接 · 网络延迟 %d ms", max(int64(1), rtt.Milliseconds())))
			}
		})
	}
	go func() {
		err := link.run(addr)
		msg := "已断开"
		if err != nil && ctx.Err() == nil {
			msg = "连接失败，请检查地址和网络权限"
			log.Print(err)
		}
		cancel()
		mygo.RunOnMain(func() {
			p.queue = nil
			p.link = nil
			p.ready.Set(false)
			p.connected.Set("暂无连接")
			p.verify.Set(false)
			p.sessionActive.Set(false)
			p.busy.Set(false)
			p.connecting.Set(false)
			p.text.Set("")
			p.status.Set(msg)
		})
	}()
}
func (p *panel) disconnect() {
	if desktopDisconnect != nil {
		desktopDisconnect(p)
		return
	}
	if p.link != nil {
		p.link.cancel()
	}
}
func (p *panel) confirm() {
	if desktopConfirm != nil {
		desktopConfirm(p)
		return
	}
	if p.link != nil && p.verify.Get() {
		p.verify.Set(false)
		p.link.confirm <- struct{}{}
	}
}
func (p *panel) connect() {
	addr := strings.TrimSpace(p.host.Get())
	ip := net.ParseIP(addr)
	if ip.To4() == nil || ip.IsUnspecified() {
		p.status.Set("请输入电脑的 IPv4 地址")
		return
	}
	if desktopConnect != nil {
		desktopConnect(p, addr)
		return
	}
	p.start(addr, func(ctx context.Context, in <-chan event, out chan<- event) error {
		out <- event{enter, 0, padMode}
		mygo.RunOnMain(func() { p.queue = out; p.ready.Set(true); p.connected.Set("已连接 · " + addr) })
		defer mygo.RunOnMain(func() { p.queue = nil; p.ready.Set(false); p.connected.Set("暂无连接") })
		select {
		case <-ctx.Done():
		case <-in:
		}
		return nil
	})
}

// 控件回调不能阻塞主线程。遇到拥塞时关闭会话，让电脑释放所有远程按键。
func (p *panel) send(events ...event) {
	if p.queue == nil {
		return
	}
	for _, e := range events {
		select {
		case p.queue <- e:
		default:
			p.disconnect()
			return
		}
	}
}
func (p *panel) click(flag int32) { p.send(event{button, flag, 0}, event{button, flag * 2, 0}) }
func (p *panel) press(code int32) { p.send(event{key, code, 0}, event{key, code, 2}) }
func (p *panel) submit() {
	text := []rune(p.text.Get())
	if len(text) > 256 {
		p.status.Set("每次最多发送 256 个字符")
		return
	}
	for _, r := range text {
		p.send(event{character, r, 0})
	}
	p.text.Set("")
}
func (p *panel) touchSurface() {
	var startX, startY, lastX, lastY float32
	var tracking, moved bool
	ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Radius(14), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center), s.Justify(s.Center)).OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			tracking = true
			moved = false
			startX, startY = e.X, e.Y
			lastX, lastY = e.X, e.Y
		case ui.PointerMove:
			if !tracking {
				return
			}
			dx, dy := e.X-startX, e.Y-startY
			if dx*dx+dy*dy > 16 {
				moved = true
			}
			if moved {
				p.send(event{motion, int32((e.X - lastX) * 2), int32((e.Y - lastY) * 2)})
				lastX, lastY = e.X, e.Y
			}
		case ui.PointerRelease:
			if tracking && !moved {
				p.click(2)
			}
			tracking = false
		case ui.PointerCancel:
			tracking = false
		}
	}).Children(func() { ui.Text("滑动移动指针，轻点单击").Style(s.TextColor(s.Palette.TextMuted)) })
}

func (p *panel) padButtons() {
	ui.Row().Style(s.Gap(8)).Children(func() {
		ui.Button("左键").OnClick(func() { p.click(2) })
		ui.Button("右键").OnClick(func() { p.click(8) })
		ui.Button("上滚").OnClick(func() { p.send(event{button, 2048, 120}) })
		ui.Button("下滚").OnClick(func() { p.send(event{button, 2048, -120}) })
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.TextInput(p.text).Placeholder("输入文字").OnSubmit(p.submit).Style(s.Grow(1))
		ui.PrimaryButton("发送").OnClick(p.submit)
	})
	ui.Row().Style(s.Gap(8)).Children(func() {
		ui.Button("退格").OnClick(func() { p.press(8) })
		ui.Button("回车").OnClick(func() { p.press(13) })
		ui.Button("Esc").OnClick(func() { p.press(27) })
	})
}

var hasReceiver bool
var detectTV func(*ui.Signal[bool])
var controllerControls func(*panel)
var startDesktop func(*panel)
var desktopBoard func(*panel)
var desktopUI bool
var desktopPosition bool
var desktopConnect func(*panel, string)
var desktopDisconnect func(*panel)
var desktopConfirm func(*panel)
var desktopShare func(*panel)
var desktopSendFile func(*panel)
var desktopPositionChanged func(*panel, string)
var desktopWindowReady func(*panel)
var desktopWindowClose func(*mygo.CloseEvent)
var desktopQuit func()

// 手机纵向堆叠，平板和横屏采用左右布局。遥控器模式可以手动切换，
// 避免仅按分辨率把大屏平板识别成电视。
func (p *panel) view() {
	ground := s.LightDark(s.Hex("#EAF0F4"), s.Hex("#111820"))
	cardSurface := s.LightDark(s.Hex("#FFFFFF"), s.Hex("#1C2731"))
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16, 16, 18, 16), s.Gap(14), s.Background(ground))
	size := root.Size()
	remote := ui.NewSignal(false)
	if detectTV != nil {
		tv := ui.NewSignal(false)
		ctx := ui.Current()
		ui.Watch(tv.Get, func(value, old bool) { ctx.SetSpatialFocus(value); remote.Set(value) })
		detectTV(tv)
	}
	wide := func() bool { return size.Get().Width >= 660 }
	root.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			// 品牌图形与 Windows 面板、托盘图标同一套形状（brand.go），
			// 用透明底位图贴到当前底色上，深浅色主题都不会带出方框。
			ui.Image(ui.NewBitmap(brandImage(96))).Label("TwinDesk").Style(s.Width(32), s.Height(32))
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text("TwinDesk").Style(s.FontSize(21), s.FontWeight(s.Bold))
				ui.Text(p.status.Get).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
			})
			// 设置入口在 Windows 与 Linux 面板都有；Android 没有这个窗口，按钮不出现。
			if openSettings != nil {
				ui.Button("⚙ 设置").OnClick(openSettings)
			}
		})
		ui.Show(p.busy.Get, func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
					card := s.Of(s.Width(s.Fill), s.Padding(18), s.Gap(12), s.Radius(20), s.Background(cardSurface))
					ui.Column().Style(card).Children(func() {
						ui.Text("连接状态").Style(s.FontSize(18), s.FontWeight(s.Bold))
						ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
							ui.Text("本机").Style(s.FontSize(16), s.FontWeight(s.Bold))
							ui.Text("────────→").Style(s.TextColor(s.Palette.TextMuted))
							ui.Text("主控机").Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
						})
						ui.Text(p.status.Get).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
						ui.Show(p.verify.Get, func() {
							ui.PrimaryButton("校验码一致，连接并记住设备").Style(s.Height(50), s.Width(s.Fill)).OnClick(func() {
								if p.link != nil && p.verify.Get() {
									p.verify.Set(false)
									p.link.confirm <- struct{}{}
								}
							})
						})
						ui.Button("断开连接").Style(s.Height(48), s.Width(s.Fill)).OnClick(p.disconnect)
					})
					ui.Show(p.ready.Get, func() {
						ui.Column().Style(card).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text("触控操作").Style(s.FontSize(18), s.FontWeight(s.Bold))
								ui.Box().Style(s.Grow(1))
								ui.Button(func() string {
									if remote.Get() {
										return "切换到触控板"
									}
									return "电视遥控器"
								}).OnClick(func() { remote.Set(!remote.Get()) })
							})
							ui.Show(remote.Get, p.remotePad, func() {
								ui.Show(wide, func() {
									ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Gap(16)).Children(func() {
										ui.Column().Style(s.Grow(1), s.Height(s.Fill)).Children(p.touchSurface)
										ui.Column().Style(s.Width(312), s.Gap(14)).Children(p.padButtons)
									})
								}, func() { p.touchSurface(); p.padButtons() })
							})
						})
					})
				})
			})
		}, func() {
			ui.Show(func() bool { return desktopUI }, func() {
				// Windows 与 Linux PC 端共用 MyGo 的连接面板结构，平台回调只提供各自的屏幕排列内容。
				ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(18)).Children(func() {
					// 桌面左栏内容通常高于窗口；在横向 Row 中同时声明高度填充和增长，
					// 让滚动视口占满可用客户区，避免末尾卡片被窗口底边裁切。
					ui.ScrollView().Style(s.Width(430), s.Height(s.Fill), s.Grow(1)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.Padding(0, 0, 96, 0)).Children(func() {
							card := s.Of(s.Width(s.Fill), s.Padding(18), s.Gap(12), s.Radius(16), s.Background(cardSurface))
							ui.Column().Style(card).Children(func() {
								ui.Text("连接设备").Style(s.FontSize(20), s.FontWeight(s.Bold))
								if controllerControls != nil {
									controllerControls(p)
								}
								ui.Show(func() bool { return desktopPosition }, func() {
									ui.Select(p.position, []string{"右侧", "左侧", "下方", "上方"}).Label("设备位置").Style(s.Width(s.Fill)).Disabled(func() bool { return p.connecting.Get() || p.busy.Get() })
									ui.Watch(p.position.Get, func(value, _ string) {
										if desktopPositionChanged != nil {
											desktopPositionChanged(p, value)
										}
									})
								})
								ui.Text("对端 IPv4").Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
								ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
									ui.TextInput(p.host).Placeholder("例如 192.168.1.20").OnSubmit(p.connect).Style(s.Grow(1), s.Height(42)).Disabled(func() bool { return p.connecting.Get() || p.busy.Get() })
									ui.PrimaryButton("连接电脑").Style(s.Width(132), s.Height(42)).Disabled(func() bool { return p.connecting.Get() || p.busy.Get() }).OnClick(p.connect)
								})
							})
							if hasReceiver {
								ui.Column().Style(card).Children(func() { ui.Text("本机 IPv4").Style(s.FontSize(20), s.FontWeight(s.Bold)); receiverControls(p) })
							}
							ui.Column().Style(card).Children(func() {
								ui.Text("连接状态").Style(s.FontSize(18), s.FontWeight(s.Bold))
								ui.Text(p.status.Get).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
								ui.Text(p.connected.Get).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
								ui.Show(p.verify.Get, func() {
									ui.PrimaryButton("校验码一致，连接并记住设备").Style(s.Width(s.Fill), s.Height(42)).OnClick(func() {
										p.confirm()
									})
								})
								ui.Show(p.sessionActive.Get, func() { ui.Button("断开连接").Style(s.Width(s.Fill), s.Height(40)).OnClick(p.disconnect) })
								ui.Show(p.busy.Get, func() { ui.Button("断开连接").Style(s.Width(s.Fill), s.Height(40)).OnClick(p.disconnect) })
							})
							if desktopShare != nil || desktopSendFile != nil {
								ui.Column().Style(card).Children(func() {
									ui.Text("共享").Style(s.FontSize(18), s.FontWeight(s.Bold))
									ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
										if desktopShare != nil {
											ui.Button(p.clipLabel.Get).Style(s.Grow(1), s.Height(40)).OnClick(func() { desktopShare(p) })
										}
										if desktopSendFile != nil {
											ui.Button("发送文件…").Style(s.Grow(1), s.Height(40)).Disabled(func() bool { return !p.fileReady.Get() }).OnClick(func() { desktopSendFile(p) })
										}
									})
									ui.Text("只向所选设备发送：剪贴板 8 MiB，文件 512 MiB。").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
								})
							}
							ui.Column().Style(card).Children(func() {
								ui.Text("可信设备").Style(s.FontSize(18), s.FontWeight(s.Bold))
								ui.Text("清除记录后，之后连接需要重新核对校验码。").Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
								ui.Button("清除全部可信设备").Style(s.Width(s.Fill), s.Height(40), s.TextColor(s.Palette.Danger)).OnClick(func() {
									if err := forgetAll(); err != nil {
										p.status.Set("清除信任失败")
									} else {
										p.status.Set("已清除信任")
									}
								})
							})
						})
					})
					ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Gap(12)).Children(func() {
						ui.Text("屏幕排列").Style(s.FontSize(20), s.FontWeight(s.Bold))
						if desktopBoard != nil {
							desktopBoard(p)
						}
					})
				})
			}, func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
						card := s.Of(s.Width(s.Fill), s.Padding(18), s.Gap(12), s.Radius(20), s.Background(cardSurface))
						ui.Column().Style(card).Children(func() {
							ui.Text("连接电脑").Style(s.FontSize(20), s.FontWeight(s.Bold))
							if controllerControls != nil {
								controllerControls(p)
							}
							ui.Text("输入电脑的局域网 IPv4 地址").Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
							ui.TextInput(p.host).Placeholder("例如 192.168.1.20").OnSubmit(p.connect).Style(s.Width(s.Fill), s.Height(52))
							ui.PrimaryButton(func() string {
								if remote.Get() {
									return "连接并使用遥控器"
								}
								return "连接并使用触控板"
							}).Style(s.Height(52), s.Width(s.Fill)).OnClick(p.connect)
						})
						if hasReceiver {
							ui.Column().Style(card).Children(func() {
								ui.Text("本机作为被控设备").Style(s.FontSize(20), s.FontWeight(s.Bold))
								receiverControls(p)
							})
						}
						ui.Column().Style(card).Children(func() {
							ui.Text("可信设备").Style(s.FontSize(17), s.FontWeight(s.Bold))
							ui.Text("清除记录后，之后连接需要重新核对校验码。").Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
							ui.Button("清除全部可信设备").Style(s.Height(48), s.Width(s.Fill), s.TextColor(s.Palette.Danger)).OnClick(func() {
								if err := forgetAll(); err != nil {
									p.status.Set("清除信任失败")
									return
								}
								p.status.Set("已清除信任")
							})
						})
					})
				})
			})
		})
	})
}

// 遥控器模式把方向键用于光标移动，退出该视图时 MyGo 一并注销快捷键。
func (p *panel) remotePad() {
	ui.Text("方向键移动 · 确认键单击 · 返回键断开").Style(s.FontSize(20))
	for key, delta := range map[ui.Key]point{ui.KeyLeft: {-22, 0}, ui.KeyRight: {22, 0}, ui.KeyUp: {0, -22}, ui.KeyDown: {0, 22}} {
		ui.Shortcut(0, key, func() { p.send(event{motion, delta.x, delta.y}) })
	}
	ui.Shortcut(0, ui.KeyEnter, func() { p.click(2) })
	ui.Shortcut(0, ui.KeyEscape, p.disconnect)
	ui.PrimaryButton("单击").Style(s.Height(60), s.Width(s.Fill)).OnClick(func() { p.click(2) }).AutoFocus()
}
func newPanel() *panel {
	return &panel{host: ui.NewSignal(""), text: ui.NewSignal(""), localAddress: ui.NewSignal(""), nearby: ui.NewSignal(""), selectedNearby: ui.NewSignal(""), position: ui.NewSignal("右侧"), connected: ui.NewSignal("暂无连接"), clipLabel: ui.NewSignal("○ 剪贴板同步：已关闭"), clipOn: ui.NewSignal(false), fileReady: ui.NewSignal(false), status: ui.NewSignal("请在目标电脑上开启等待连接"), busy: ui.NewSignal(false), verify: ui.NewSignal(false), ready: ui.NewSignal(false), sessionActive: ui.NewSignal(false), connecting: ui.NewSignal(false)}
}

func runMobile() {
	p := newPanel()
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { p.disconnect() })
	mygo.App.WhenReady(func() {
		if startDesktop != nil {
			startDesktop(p)
		}
		width, height := 420, 620
		if desktopUI {
			width, height = 1120, 760
		}
		mygo.NewWindow(mygo.WindowOptions{Title: "Go TwinDesk", Width: width, Height: height, Content: ui.View(p.view)})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
