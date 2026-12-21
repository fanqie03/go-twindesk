//go:build (linux && !android) || windows

package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 设置窗口在 Windows 与 Linux 桌面端共用：左栏是分组，右栏放该组的卡片。
// 更新相关控件直接读写 MyGo 更新插件的偏好（updater.json），不再由应用自己维护一份，
// 避免更新窗口与设置页各说一套。
type settingsPanel struct {
	query         *ui.Signal[string]
	section       *ui.Signal[string]
	autoChecks    *ui.Signal[bool]
	autoDownloads *ui.Signal[bool]
	lastCheck     *ui.Signal[string]
	version       *ui.Signal[string]
	enabled       *ui.Signal[bool]
}

// 分组顺序与图标固定：搜索只过滤标签，不会把分组内容拆散。
var settingsSections = []struct {
	name string
	icon string
}{
	{"通用", "◎"},
	{"共享", "⇄"},
	{"更新", "↻"},
}

var settingsWindow *mygo.Window

func init() {
	openSettings = openSettingsWindow
}

func newSettingsPanel() *settingsPanel {
	p := &settingsPanel{
		query:         ui.NewSignal(""),
		section:       ui.NewSignal("更新"),
		autoChecks:    ui.NewSignal(updater.AutomaticChecks()),
		autoDownloads: ui.NewSignal(updater.AutomaticDownloads()),
		lastCheck:     ui.NewSignal(""),
		version:       ui.NewSignal(mygo.App.Version()),
		enabled:       ui.NewSignal(mygo.Updater.Enabled()),
	}
	p.refresh()
	// 更新窗口也会改这两项偏好，检查完成后上次检查时间同样会变；
	// 统一从插件读回，设置页不自己记账。
	updater.OnChange(func() { mygo.RunOnMain(p.refresh) })
	return p
}

func (p *settingsPanel) refresh() {
	p.autoChecks.Set(updater.AutomaticChecks())
	p.autoDownloads.Set(updater.AutomaticDownloads())
	p.version.Set(mygo.App.Version())
	p.enabled.Set(mygo.Updater.Enabled())
	p.lastCheck.Set(lastCheckLabel(updater.LastCheck()))
}

// openSettingsWindow 打开唯一的设置窗口；它关闭时只隐藏，再次打开沿用同一实例，
// 免得每次点开都重建一套信号和窗口。
func openSettingsWindow() {
	mygo.RunOnMain(func() {
		if settingsWindow != nil {
			settingsWindow.Show()
			settingsWindow.Focus()
			return
		}
		panel := newSettingsPanel()
		settingsWindow = mygo.NewWindow(mygo.WindowOptions{Title: "Go TwinDesk · 设置", Width: 760, Height: 620, MinWidth: 660, MinHeight: 520, Content: ui.View(panel.view)})
		settingsWindow.OnClose(func(e *mygo.CloseEvent) {
			e.PreventDefault()
			settingsWindow.Hide()
		})
	})
}

func (p *settingsPanel) view() {
	side := s.LightDark(s.Hex("#F5F6F8"), s.Hex("#161D24"))
	pane := s.LightDark(s.Hex("#FFFFFF"), s.Hex("#1B242E"))
	// 两个方向的偏好都要回写插件；只在真的不同时才写，避免 OnChange 回调把信号再写回来形成抖动。
	ui.Watch(p.autoChecks.Get, func(value, _ bool) {
		if updater.AutomaticChecks() != value {
			updater.SetAutomaticChecks(value)
		}
	})
	ui.Watch(p.autoDownloads.Get, func(value, _ bool) {
		if updater.AutomaticDownloads() != value {
			updater.SetAutomaticDownloads(value)
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(200), s.Height(s.Fill), s.Padding(14, 12, 14, 12), s.Gap(10), s.Background(side)).Children(func() {
			ui.TextInput(p.query).Placeholder("搜索").Style(s.Width(s.Fill), s.Height(34))
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				for _, item := range visibleSettingsSections(p.query.Get()) {
					name := item.name
					selected := p.section.Get() == name
					row := s.Of(s.Width(s.Fill), s.Padding(9, 10), s.Radius(8), s.Gap(8))
					text := s.Palette.Text
					if selected {
						row = s.Of(row, s.Background(s.Palette.Accent.Alpha(0.16)))
						text = s.Palette.Accent
					}
					ui.Box().Style(row).Children(func() {
						ui.Text(item.icon+"  "+name).Style(s.FontSize(14), s.TextColor(text))
					}).OnPointer(func(e ui.PointerEvent) {
						if e.Kind == ui.PointerPress {
							p.section.Set(name)
						}
					})
				}
				if len(visibleSettingsSections(p.query.Get())) == 0 {
					ui.Text("没有匹配的设置项").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				}
			})
		})
		ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Padding(24, 24, 24, 24), s.Gap(18), s.Background(pane)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Text(p.section.Get).Style(s.FontSize(20), s.FontWeight(s.Bold))
				ui.Box().Style(s.Grow(1))
				ui.Button("✕").OnClick(func() { settingsWindow.Hide() })
			})
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				switch p.section.Get() {
				case "通用":
					p.generalSection()
				case "共享":
					p.shareSection()
				default:
					p.updateSection()
				}
			})
		})
	})
}

func visibleSettingsSections(query string) []struct {
	name string
	icon string
} {
	query = strings.TrimSpace(strings.ToLower(query))
	if query == "" {
		return settingsSections
	}
	var matched []struct {
		name string
		icon string
	}
	for _, item := range settingsSections {
		if strings.Contains(strings.ToLower(item.name), query) {
			matched = append(matched, item)
		}
	}
	return matched
}

func settingsCard(color ...s.Attr) s.Attr {
	card := s.Of(s.Width(s.Fill), s.Radius(12), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface))
	return s.Of(append([]s.Attr{card}, color...)...)
}

// settingRow 是卡片里的一行：左侧标题与说明，右侧控件；control 为 nil 时右侧留空，
// 用于纯说明行。分隔线由调用方补，最后一行之后不留线。
func settingRow(title, subtitle string, control func()) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(16, 16), s.Gap(16), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
			ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Bold))
			if subtitle != "" {
				ui.Text(subtitle).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			}
		})
		if control != nil {
			control()
		}
	})
}

func (p *settingsPanel) updateSection() {
	autoChecksHint := "每天检查一次是否有新版本；上次检查：" + p.lastCheck.Get()
	if !p.enabled.Get() {
		autoChecksHint = "当前版本不能自动更新：开发构建，或应用装在系统包管理器管理的目录里"
	}
	ui.Column().Style(settingsCard()).Children(func() {
		settingRow("自动检查更新", autoChecksHint, func() {
			ui.Toggle(p.autoChecks, "").Disabled(func() bool { return !p.enabled.Get() })
		})
		ui.Divider()
		settingRow("自动下载并安装", "在后台下载新版本，下次打开时生效", func() {
			ui.Toggle(p.autoDownloads, "").Disabled(func() bool { return !p.enabled.Get() || !p.autoChecks.Get() })
		})
		ui.Divider()
		ui.Row().Style(s.Width(s.Fill), s.Padding(16, 16), s.Gap(16), s.Align(s.Center)).Children(func() {
			ui.Text("当前版本 " + p.version.Get()).Style(s.FontSize(14))
			ui.Box().Style(s.Grow(1))
			ui.Button("检查更新").Disabled(func() bool { return !p.enabled.Get() }).OnClick(p.checkNow)
		})
	})
	ui.Text("更新由发布签名验证：只安装签名通过的版本，装完保留上一版，新版启动失败会自动还原。").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.MaxLines(3))
}

func (p *settingsPanel) checkNow() {
	// 更新窗口自己负责"检查中/已是最新/有新版"的界面与不可更新的原因，
	// 设置页不复制这些文案。
	updater.CheckForUpdates()
}

func (p *settingsPanel) generalSection() {
	port := fmt.Sprintf("%d", 24808)
	ui.Column().Style(settingsCard()).Children(func() {
		settingRow("版本", mygo.App.Version(), nil)
		ui.Divider()
		settingRow("局域网发现", "UDP "+port+"：接收端周期广播设备名，主控端据此列出同网段电脑", nil)
		ui.Divider()
		settingRow("会话", "TCP "+port+"：TLS 1.3 承载手势、按键与共享数据", nil)
	})
	ui.Text("可信设备在主面板「可信设备」卡片里清除；清除后再次连接需要重新核对校验码。").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.MaxLines(3))
}

func (p *settingsPanel) shareSection() {
	ui.Column().Style(settingsCard()).Children(func() {
		settingRow("剪贴板同步", "每项最多 8 MiB，PNG 最多 1600 万像素", nil)
		ui.Divider()
		settingRow("文件传输", "单文件最多 512 MiB，接收时先暂存到临时文件", nil)
	})
	ui.Text("共享只发往主面板当前选中的设备：开关和「发送文件…」入口都在主面板的「共享」区，与托盘菜单同一份状态。").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.MaxLines(3))
}

// lastCheckLabel 把上次检查时间写成"20 分钟前"这类相对说法，跨天后回落到日期，
// 免得常驻几天后出现"4320 分钟前"。
func lastCheckLabel(t time.Time) string {
	if t.IsZero() {
		return "尚未检查"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	default:
		return t.Format("1月2日")
	}
}
