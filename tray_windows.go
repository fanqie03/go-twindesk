package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"os/exec"
	"runtime/debug"
	"syscall"

	"github.com/egoist/mygo"
)

// GUI 进程调用 gh 时不弹出额外控制台。
func githubCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

var (
	tray            *mygo.Tray
	disconnectItem  *mygo.MenuItem
	hidden          bool
	emptyWorkingSet = syscall.NewLazyDLL("kernel32.dll").NewProc("K32EmptyWorkingSet")
)

// 直接绘制两块屏幕，图标随单文件程序发布。
func trayIcon() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	fill := func(rect image.Rectangle, c color.RGBA) {
		draw.Draw(img, rect, image.NewUniform(c), image.Point{}, draw.Src)
	}
	blue := color.RGBA{28, 99, 220, 255}
	white := color.RGBA{244, 249, 255, 255}
	fill(image.Rect(0, 2, 32, 30), blue)
	for _, x := range []int{2, 18} {
		fill(image.Rect(x, 8, x+12, 20), white)
		fill(image.Rect(x+2, 10, x+10, 18), blue)
		fill(image.Rect(x+4, 20, x+8, 24), white)
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

// 所有窗口与托盘状态都在 MyGo 主线程更新。托盘创建失败时保留正常关闭路径。
func initTray() {
	var err error
	tray, err = mygo.NewTray(mygo.TrayOptions{Icon: trayIcon(), ToolTip: "TwinDesk"})
	if err != nil {
		log.Print(err)
		return
	}
	disconnectItem = &mygo.MenuItem{Label: "断开全部连接", Disabled: true, Click: func(*mygo.MenuItem, *mygo.Window) { disconnect() }}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "检查更新…", Click: func(*mygo.MenuItem, *mygo.Window) { go checkRelease(true) }},
		{Label: "同步剪贴板 · 所选设备", Type: mygo.MenuItemCheckbox, Click: func(item *mygo.MenuItem, _ *mygo.Window) { item.SetChecked(toggleClipboard(selectedPeer)) }},
		{Label: "发送文件到所选设备…", Click: func(*mygo.MenuItem, *mygo.Window) { chooseFile(selectedPeer()) }},
		{Label: "登录时启动", Type: mygo.MenuItemCheckbox, Checked: mygo.App.OpenAtLogin(), Click: func(item *mygo.MenuItem, _ *mygo.Window) {
			if err := mygo.App.SetOpenAtLogin(item.Checked); err != nil {
				item.SetChecked(mygo.App.OpenAtLogin())
				showPanel()
				update("无法设置登录启动", false)
			}
		}},
		{Label: "打开 TwinDesk", Click: func(*mygo.MenuItem, *mygo.Window) { showPanel() }},
		disconnectItem,
		{Label: "忘记全部可信设备", Click: func(*mygo.MenuItem, *mygo.Window) {
			showPanel()
			if current != nil || hasPeers() {
				update("请先断开全部连接后再清除信任", false)
				return
			}
			if err := forgetAll(); err != nil {
				update("清除信任失败", false)
				return
			}
			update("已清除信任，下次连接需要重新配对", false)
		}}, mygo.Separator(),
		{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { quit() }},
	})
	tray.OnClick(showPanel)
	tray.OnRightClick(func() { tray.SetMenu(menu); defer tray.SetMenu(nil); tray.PopUpMenu() })
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { tray.Destroy() })
}

func showPanel() {
	hidden = false
	user.NewProc("ShowWindow").Call(window, 9) // SW_RESTORE
	user.NewProc("SetForegroundWindow").Call(window)
	syncDiscovery()
}

func hidePanel() {
	if hidden {
		return
	}
	hidden = true
	user.NewProc("ShowWindow").Call(window, 0)
	syncDiscovery()
	// 只在进入后台时主动归还空闲堆页，不在输入热路径定时触发 GC。
	debug.FreeOSMemory()
	// 只在收起窗口时提示 Windows 移出可回收的驻留页。仍在使用的页会按需调回，
	// 该操作不减少进程的私有提交量，也不在常驻期间反复执行。
	emptyWorkingSet.Call(^uintptr(0)) // GetCurrentProcess 伪句柄
}

func hasPeers() bool {
	for _, p := range peersByEdge {
		if p != nil {
			return true
		}
	}
	return false
}

func disconnect() {
	for _, p := range peersByEdge {
		if p != nil {
			p.cancel()
		}
	}
	if current != nil {
		current.cancel()
	}
}

// 等待会话回收钩子、释放按键后，再由主线程结束消息循环。
func quit() {
	closing = true
	syncDiscovery()
	if current != nil || hasPeers() {
		disconnect()
		return
	}
	mygo.App.Quit()
}
