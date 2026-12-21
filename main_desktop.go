//go:build (linux && !android) || windows

package main

import (
	"log"
	"runtime/debug"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var mainPanel *panel
var mainPanelWindow *mygo.Window

func main() {
	debug.SetMemoryLimit(32 << 20)
	mainPanel = newPanel()
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		if desktopQuit != nil {
			desktopQuit()
		} else {
			mainPanel.disconnect()
		}
	})
	mygo.App.WhenReady(func() {
		if startDesktop != nil {
			startDesktop(mainPanel)
		}
		mainPanelWindow = mygo.NewWindow(mygo.WindowOptions{Title: "Go TwinDesk · 跨机键鼠", Width: 1120, Height: 760, MinWidth: 900, MinHeight: 640, Content: ui.View(mainPanel.view)})
		mainPanelWindow.OnClose(func(e *mygo.CloseEvent) {
			if desktopWindowClose != nil {
				desktopWindowClose(e)
			}
		})
		if desktopWindowReady != nil {
			desktopWindowReady(mainPanel)
		}
	})
	// 更新插件必须在 App.Run 之前安装：它自己安排启动后不久的那次检查，
	// 之后的检查按天进行，无需应用再挂启动检查。
	if startUpdates != nil {
		startUpdates()
	}
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
