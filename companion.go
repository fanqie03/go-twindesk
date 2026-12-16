//go:build darwin || android

package main

import (
	"context"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"log"
	"net"
	"strings"
)

// 手机与 Mac 共用前台触控板。只在双方核对校验码以后才创建输入队列。
type panel struct {
	host, text, status  *ui.Signal[string]
	busy, verify, ready *ui.Signal[bool]
	link                *session
	queue               chan<- event
}

func (p *panel) start(addr string, handler func(context.Context, <-chan event, chan<- event) error) {
	if p.link != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	link := &session{ctx: ctx, cancel: cancel, handle: handler, confirm: make(chan struct{}, 1)}
	p.link = link
	p.busy.Set(true)
	p.status.Set("正在连接…")
	link.report = func(msg string, ask bool) {
		mygo.RunOnMain(func() {
			if p.link == link && ctx.Err() == nil {
				p.status.Set(msg)
				p.verify.Set(ask)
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
			p.verify.Set(false)
			p.busy.Set(false)
			p.text.Set("")
			p.status.Set(msg)
		})
	}()
}
func (p *panel) disconnect() {
	if p.link != nil {
		p.link.cancel()
	}
}
func (p *panel) connect() {
	addr := strings.TrimSpace(p.host.Get())
	ip := net.ParseIP(addr)
	if ip.To4() == nil || ip.IsUnspecified() {
		p.status.Set("请输入电脑的 IPv4 地址")
		return
	}
	p.start(addr, func(ctx context.Context, in <-chan event, out chan<- event) error {
		out <- event{enter, 0, padMode}
		mygo.RunOnMain(func() { p.queue = out; p.ready.Set(true) })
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
func (p *panel) pad() {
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
func (p *panel) view() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(48, 18, 30, 18), s.Gap(14)).Children(func() {
		ui.Text("TwinDesk").Style(s.FontSize(26), s.FontWeight(s.Bold))
		ui.Text(p.status.Get)
		ui.Show(p.busy.Get, func() {
			ui.Show(p.verify.Get, func() {
				ui.PrimaryButton("两端校验码一致，允许连接").OnClick(func() {
					if p.link != nil && p.verify.Get() {
						p.verify.Set(false)
						p.link.confirm <- struct{}{}
					}
				})
			})
			ui.Button("断开连接").OnClick(p.disconnect)
			ui.Show(p.ready.Get, p.pad)
		}, func() {
			ui.TextInput(p.host).Placeholder("接收端 IPv4 地址").OnSubmit(p.connect)
			ui.PrimaryButton("连接并使用触控板").OnClick(p.connect)
			receiverControls(p)
		})
	})
}
func main() {
	p := &panel{host: ui.NewSignal(""), text: ui.NewSignal(""), status: ui.NewSignal("请在目标电脑上开启等待连接"), busy: ui.NewSignal(false), verify: ui.NewSignal(false), ready: ui.NewSignal(false)}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { p.disconnect() })
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{Title: "Go TwinDesk", Width: 420, Height: 620, Content: ui.View(p.view)})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
