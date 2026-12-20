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
		if checkDesktopRelease != nil {
			go checkDesktopRelease(false)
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
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
