//go:build windows

package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func receiverControls(p *panel) {
	ui.Text(addresses()).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
	ui.Button("作为被控设备等待连接").Style(s.Width(s.Fill), s.Height(42)).Disabled(func() bool { return p.sessionActive.Get() || p.busy.Get() }).OnClick(func() {
		windowsPanelPosition(p, p.position.Get())
		start("")
	})
	ui.Text("Windows 可作为键鼠主控或被控端。连接后的屏幕方向与状态显示在右侧。")
}
