package main

import (
	"context"
	"errors"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	_ "go-twindesk/androidinput"
	"strings"
	"time"
	"unicode/utf8"
)

type deviceInfo struct {
	Enabled, TV   bool
	Width, Height int32
	Dir           string
	IPs           []string
}

func androidInfo(ctx context.Context) (deviceInfo, error) {
	var info deviceInfo
	err := mygo.Native("twindesk").Call(ctx, "info", nil, &info)
	return info, err
}
func init() {
	hasReceiver = true
	detectTV = func(remote *ui.Signal[bool]) {
		go func() {
			info, err := androidInfo(context.Background())
			if err != nil {
				return
			}
			mygo.RunOnMain(func() { remote.Set(info.TV) })
		}()
	}
}
func receiverControls(p *panel) {
	if !p.localAddressRequested {
		p.localAddressRequested = true
		go func() {
			info, err := androidInfo(context.Background())
			if err != nil {
				return
			}
			mygo.RunOnMain(func() {
				if p.localAddress != nil {
					p.localAddress.Set(strings.Join(info.IPs, "   "))
				}
			})
		}()
	}
	ui.Text("局域网 IPv4").Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
	ui.Text(func() string {
		if p.localAddress == nil || p.localAddress.Get() == "" {
			return "正在读取网络地址…"
		}
		return p.localAddress.Get()
	}).Style(s.FontSize(16))
	ui.Button("作为被控设备等待连接").Style(s.Height(46)).OnClick(func() {
		go func() {
			info, err := androidInfo(context.Background())
			mygo.RunOnMain(func() {
				if err != nil || !info.Enabled {
					p.status.Set("请在无障碍设置中启用 TwinDesk 后重试")
					return
				}
				p.start("", androidReceive)
			})
		}()
	})
	ui.Text("配对后，电脑可以点击、滑动和编辑聚焦的文本框。")
	ui.Button("打开无障碍设置").OnClick(func() { go mygo.Native("twindesk").Call(context.Background(), "settings", nil, nil) })
}

// 鼠标位移按显示帧合并，点击和文字操作按顺序送入系统服务。
func androidReceive(ctx context.Context, in <-chan event, out chan<- event) error {
	info, err := androidInfo(ctx)
	if err != nil || !info.Enabled {
		return errors.New("请启用 TwinDesk 无障碍服务")
	}
	size := point{info.Width - 1, info.Height - 1}
	p := point{size.x / 2, size.y / 2}
	var entry edge
	var enabled, pad, dirty, shift, down bool
	send := func(ctx context.Context, op, text string, delta int32) error {
		return mygo.Native("twindesk").Call(ctx, "input", map[string]any{"op": op, "x": p.x, "y": p.y, "text": text, "delta": delta}, nil)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		send(cleanup, "hide", "", 0)
	}()
	tick := time.NewTicker(time.Second / 60)
	defer tick.Stop()
	for {
		var e event
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			if !dirty || !enabled {
				continue
			}
			dirty = false
			if err := send(ctx, "move", "", 0); err != nil {
				return err
			}
			continue
		case e = <-in:
		}
		if !enabled && e.Kind != enter {
			continue
		}
		op, text := "", ""
		switch e.Kind {
		case enter:
			pad = e.B == padMode
			enabled = true
			if !pad {
				if !edge(e.B).valid() {
					return errors.New("无效方向")
				}
				entry = edge(e.B).opposite()
				p = entry.position(e.A, 10, size)
			}
			op = "move"
		case leave:
			enabled = false
			down = false
			shift = false
			op = "hide"
		case motion:
			next := point{p.x + e.A, p.y + e.B}
			dist := entry.distance(next, size)
			if !pad && !down && dist <= 0 && dist < entry.distance(p, size) {
				enabled = false
				shift = false
				op = "hide"
				select {
				case out <- event{leave, entry.ratio(next, size), 0}:
				case <-ctx.Done():
					return nil
				}
			} else {
				p = point{max(0, min(size.x, next.x)), max(0, min(size.y, next.y))}
				dirty = true
			}
		case button:
			switch e.A {
			case 2:
				down = true
				op = "down"
			case 4:
				down = false
				op = "up"
			case 16:
				op = "back"
			case 2048:
				op = "scroll"
			}
		case character:
			if utf8.ValidRune(e.A) {
				op = "text"
				text = string(e.A)
			}
		case key:
			if e.A == 160 || e.A == 161 {
				shift = e.B&2 == 0
				continue
			}
			if e.B&2 != 0 {
				continue
			}
			switch {
			case e.A == 27:
				op = "back"
			case e.A == 8:
				op = "erase"
			case e.A == 13:
				op = "text"
				text = "\n"
			case e.A == 32 || e.A >= 48 && e.A <= 57 || e.A >= 65 && e.A <= 90:
				op = "text"
				text = string(e.A)
				if !shift {
					text = strings.ToLower(text)
				}
			}
		}
		if op != "" {
			if err := send(ctx, op, text, e.B); err != nil {
				return err
			}
		}
	}
}
