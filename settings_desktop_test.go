//go:build (linux && !android) || windows

package main

import (
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

// settingsPanelForTest 只装信号，不碰更新插件的偏好文件，测试里点分组与开关不会读写用户配置。
func settingsPanelForTest() *settingsPanel {
	return &settingsPanel{
		query:         ui.NewSignal(""),
		section:       ui.NewSignal("更新"),
		autoChecks:    ui.NewSignal(true),
		autoDownloads: ui.NewSignal(false),
		lastCheck:     ui.NewSignal("20 分钟前"),
		version:       ui.NewSignal("0.5.3"),
		enabled:       ui.NewSignal(true),
	}
}

// clickSwitch 按角色取开关再点它的中心：标题文本与开关同名，按标签点会打到文本节点上。
func clickSwitch(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	n, ok := tt.AccessByRole(ui.RoleSwitch, label)
	if !ok {
		t.Fatalf("找不到开关 %q：%v", label, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: n.Bounds.X + n.Bounds.W/2, Y: n.Bounds.Y + n.Bounds.H/2})
}

// Children 在 MyGo 里只构建一次，分组切换必须靠 DynamicOn 重建，否则点了只有标题变化。
func TestSettingsSwitchesSection(t *testing.T) {
	p := settingsPanelForTest()
	tt := ui.NewTester(func() { p.view() }, 760, 620)
	defer tt.Close()

	if !tt.HasText("自动检查更新") {
		t.Fatalf("更新分组应显示更新卡片，当前文本：%v", tt.Texts())
	}
	if err := tt.Click("共享"); err != nil {
		t.Fatalf("点共享失败：%v", err)
	}
	if !tt.HasText("剪贴板同步") {
		t.Fatalf("切到共享后应显示共享卡片，当前文本：%v", tt.Texts())
	}
	if tt.HasText("每天检查一次是否有新版本；上次检查：20 分钟前") {
		t.Fatalf("切到共享后不该残留更新卡片：%v", tt.Texts())
	}
	if err := tt.Click("通用"); err != nil {
		t.Fatalf("点通用失败：%v", err)
	}
	if !tt.HasText("局域网发现") {
		t.Fatalf("切到通用后应显示协议说明，当前文本：%v", tt.Texts())
	}
}

// TestSettingsPreview 把设置窗口画成 PNG，供人工核对版式。默认跳过，
// 需要出图时设 TWINDESK_SETTINGS_PNG 为输出路径：go test -run TestSettingsPreview -v .
func TestSettingsPreview(t *testing.T) {
	out := os.Getenv("TWINDESK_SETTINGS_PNG")
	if out == "" {
		t.Skip("未设置 TWINDESK_SETTINGS_PNG")
	}
	p := settingsPanelForTest()
	tt := ui.NewTester(func() { p.view() }, 760, 620)
	defer tt.Close()
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// 开关必须是 Switch（Toggle 是工具栏的按下态按钮，长得不是开关），并且点击能翻转。
func TestSettingsSwitchesToggles(t *testing.T) {
	p := settingsPanelForTest()
	tt := ui.NewTester(func() { p.view() }, 760, 620)
	defer tt.Close()

	clickSwitch(t, tt, "自动检查更新")
	if p.autoChecks.Peek() {
		t.Fatal("点一下应关闭自动检查")
	}
	// 自动检查关掉后，自动下载被禁用，点了也不翻转。
	clickSwitch(t, tt, "自动下载并安装")
	if p.autoDownloads.Peek() {
		t.Fatal("自动检查关闭时自动下载不应可点")
	}
	// 再点回来，自动下载可以打开。
	clickSwitch(t, tt, "自动检查更新")
	if !p.autoChecks.Peek() {
		t.Fatal("再点一下应打开自动检查")
	}
	clickSwitch(t, tt, "自动下载并安装")
	if !p.autoDownloads.Peek() {
		t.Fatal("自动检查打开后自动下载应可点")
	}
}
