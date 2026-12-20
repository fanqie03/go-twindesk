//go:build windows

package main

import (
	"bytes"
	"crypto/sha256"
	"github.com/egoist/mygo"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"
	"unsafe"
)

var stopClipboard func()
var lastClip [32]byte
var applying bool
var clipTarget func() *session

func init() {
	desktopSharing = true
	checkDesktopRelease = checkRelease
	shareNotice = func(msg string) { go mygo.Dialog.Message(mygo.MessageOptions{Title: "TwinDesk", Message: msg}) }
	saveIncoming = saveFile
	applyClip = receiveClip
}
func readClip() (int32, []byte) {
	if text := mygo.Clipboard.ReadText(); text != "" {
		return clipText, []byte(text)
	}
	return clipPNG, mygo.Clipboard.ReadImage()
}

// 剪贴板监听只在用户开启后安装。回读本机转换后的 PNG，避免跨系统编码差异引起循环。
func toggleClipboard(target func() *session) bool {
	clipTarget = target
	if clipEnabled.Swap(!clipEnabled.Load()) {
		stopClipboard()
		return false
	}
	lastClip = [32]byte{}
	stopClipboard = mygo.Clipboard.OnChanged(func() {
		if applying || !clipEnabled.Load() {
			return
		}
		peer := target()
		if peer == nil || peer.sharing.Load() == nil {
			return
		}
		kind, data := readClip()
		if len(data) == 0 || len(data) > maxClip {
			return
		}
		hash := sha256.Sum256(data)
		if hash == lastClip {
			return
		}
		if peer.sharing.Load().queue(kind, data) {
			lastClip = hash
		}
	})
	return true
}
func receiveClip(peer *session, kind int32, data []byte) {
	if !clipEnabled.Load() {
		return
	}
	if kind == clipPNG {
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || int64(cfg.Width)*int64(cfg.Height) > 16000000 {
			return
		}
	} else if !utf8.Valid(data) {
		return
	}
	mygo.RunOnMain(func() {
		if !clipEnabled.Load() || clipTarget() == nil || clipTarget() != peer {
			return
		}
		applying = true
		defer func() { applying = false }()
		if kind == clipPNG {
			if err := mygo.Clipboard.WriteImage(data); err != nil {
				return
			}
		} else {
			mygo.Clipboard.WriteText(string(data))
		}
		_, stored := readClip()
		lastClip = sha256.Sum256(stored)
	})
}

// 面板按钮和托盘菜单操作同一份 clipEnabled 状态。按钮文字必须跟着状态走，
// 否则托盘里切换后在面板上看不出当前是否在发送剪贴板。
func syncShareButtons() {
	if mainPanel != nil {
		mainPanel.clipOn.Set(clipEnabled.Load())
		if clipEnabled.Load() {
			mainPanel.clipLabel.Set("● 剪贴板同步：已开启")
		} else {
			mainPanel.clipLabel.Set("○ 剪贴板同步：已关闭")
		}
		mainPanel.fileReady.Set(selectedPeer() != nil)
	}
	if clipButton == 0 {
		return
	}
	label := "○ 剪贴板同步：已关闭"
	if clipEnabled.Load() {
		label = "● 剪贴板同步：已开启"
	}
	setText.Call(clipButton, uintptr(unsafe.Pointer(wide(label))))
	// owner-draw 按钮的文字变化不会自动重绘，状态切换后要主动失效一次。
	user.NewProc("InvalidateRect").Call(clipButton, 0, 1)
	// 剪贴板开关是全局偏好，没有所选设备时也能提前打开：真发送时再看有没有目标，
	// 这样按钮始终可点，状态一眼可辨；发送文件必须先有目标，无设备时保持禁用。
	enable.Call(clipButton, 1)
	var ready uintptr
	if selectedPeer() != nil {
		ready = 1
	}
	enable.Call(fileButton, ready)
}

func sendFileTo(peer *session, path string) {
	if peer == nil || peer.sharing.Load() == nil {
		shareNotice("请先连接支持文件传输的桌面设备")
		return
	}
	if !peer.sharing.Load().queue(fileName, []byte(path)) {
		shareNotice("传输繁忙，请稍后重试")
	}
}
func chooseFile(peer *session) {
	go func() {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "选择要发送的文件"})
		if err == nil && len(files) > 0 {
			sendFileTo(peer, files[0])
		}
	}()
}

// 保存对话框由接收方决定目标路径。先写同目录临时文件，完整复制成功后再改名。
func saveFile(tmp, name string) {
	defer releaseFile()
	defer os.Remove(tmp)
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: "接收 TwinDesk 文件", DefaultPath: name})
	if err != nil || path == "" {
		return
	}
	src, err := os.Open(tmp)
	if err != nil {
		shareNotice(err.Error())
		return
	}
	defer src.Close()
	dst, err := os.CreateTemp(filepath.Dir(path), ".twindesk-*")
	if err != nil {
		shareNotice(err.Error())
		return
	}
	defer os.Remove(dst.Name())
	_, err = io.Copy(dst, src)
	closeErr := dst.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(dst.Name(), path)
	}
	if err != nil {
		shareNotice(err.Error())
	}
}
