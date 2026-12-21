package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

var desktopSharing bool

// 更新由 MyGo 的签名更新插件负责。桌面端在 App.Run 之前注册这两项，其余平台为 nil：
// 启动时安装插件，菜单与托盘里的"检查更新…"交给它。
var startUpdates func()
var checkUpdates func()

// 设置窗口是桌面端独有的界面，Android 为 nil；主面板的「设置」按钮和托盘菜单
// 都走它，因此入口只有一处实现。
var openSettings func()
var clipEnabled atomic.Bool
var shareNotice func(string)
var applyClip func(*session, int32, []byte)
var saveIncoming func(string, string)
var saving atomic.Bool

func reserveFile() bool { return saving.CompareAndSwap(false, true) }
func releaseFile()      { saving.Store(false) }

// 桌面端在 TLS 协商 v3 后才启用扩展帧。每块至多 32 KiB，键鼠帧可以穿插发送。
const (
	clipText int32 = 20 + iota
	clipPNG
	fileName
	fileBlock
	fileEnd
	fileAbort
)
const maxClip = 8 << 20
const maxFile = 512 << 20
const chunkSize = 32 << 10

type payload struct {
	kind int32
	data []byte
}
type exchange struct {
	ctx   context.Context
	parts chan payload
	token chan struct{}
}

func (x *exchange) send(kind int32, data []byte) bool {
	select {
	case <-x.ctx.Done():
		return false
	case x.parts <- payload{kind, data}:
		return true
	}
}
func (x *exchange) queue(kind int32, data []byte) bool {
	if x == nil || x.ctx.Err() != nil {
		return false
	}
	select {
	case x.token <- struct{}{}:
	default:
		return false
	}
	go func() {
		defer func() { <-x.token }()
		if kind == fileName {
			if err := x.stream(string(data)); err != nil {
				shareNotice(err.Error())
			}
			return
		}
		for len(data) > 0 {
			n := min(chunkSize, len(data))
			if !x.send(kind, data[:n]) {
				return
			}
			data = data[n:]
		}
		x.send(fileEnd, nil)
	}()
	return true
}
func (x *exchange) stream(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return err
	}
	if !stat.Mode().IsRegular() || stat.Size() > maxFile || !validName(stat.Name()) {
		return errors.New("请选择 512 MiB 以内的普通文件")
	}
	if !x.send(fileName, []byte(stat.Name())) {
		return context.Canceled
	}
	for left := stat.Size(); left > 0; {
		data := make([]byte, min(left, chunkSize))
		if _, err = io.ReadFull(f, data); err != nil {
			x.send(fileAbort, nil)
			return err
		}
		if !x.send(fileBlock, data) {
			return context.Canceled
		}
		left -= int64(len(data))
	}
	x.send(fileEnd, nil)
	return nil
}
func validName(name string) bool {
	return len(name) <= 255 && utf8.ValidString(name) && filepath.IsLocal(name) && name != "." && !strings.ContainsAny(name, "/\\:\x00\r\n")
}

// 一个会话只保留一份未完成的附件，断线时删除临时文件。
type incoming struct {
	peer    *session
	kind    int32
	name    string
	tmp     *os.File
	size    int
	buf     bytes.Buffer
	discard bool
}

func (r *incoming) clear() {
	if r.tmp != nil {
		r.tmp.Close()
		os.Remove(r.tmp.Name())
		releaseFile()
	}
	*r = incoming{peer: r.peer}
}
func (r *incoming) read(e event, src io.Reader) error {
	if e.A < 0 || e.A > chunkSize {
		return errors.New("无效的传输长度")
	}
	data := make([]byte, e.A)
	if _, err := io.ReadFull(src, data); err != nil {
		return err
	}
	switch e.Kind {
	case fileAbort:
		r.clear()
		return nil
	case fileName:
		if r.kind != 0 || !validName(string(data)) {
			return errors.New("无效文件名")
		}
		r.kind = fileName
		r.name = string(data)
		if !reserveFile() {
			r.discard = true
			return nil
		}
		f, err := os.CreateTemp("", "twindesk-*")
		if err != nil {
			releaseFile()
			return err
		}
		r.tmp = f
	case fileBlock:
		r.size += len(data)
		if r.kind != fileName || r.size > maxFile {
			return errors.New("无效文件块")
		}
		if !r.discard {
			_, err := r.tmp.Write(data)
			return err
		}
	case clipText, clipPNG:
		r.size += len(data)
		if (r.kind != 0 && r.kind != e.Kind) || r.size > maxClip {
			return errors.New("无效剪贴板内容")
		}
		r.kind = e.Kind
		if clipEnabled.Load() {
			r.buf.Write(data)
		} else {
			r.discard = true
		}
	case fileEnd:
		if r.tmp != nil {
			if err := r.tmp.Close(); err != nil {
				return err
			}
			go saveIncoming(r.tmp.Name(), r.name)
			r.tmp = nil
		} else if !r.discard && (r.kind == clipText || r.kind == clipPNG) {
			applyClip(r.peer, r.kind, r.buf.Bytes())
		}
		r.clear()
	default:
		return errors.New("未知数据类型")
	}
	return nil
}
