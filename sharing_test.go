//go:build windows

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 覆盖 TLS 上层实际复用的字节流，确认文件分块不会被识别为按键。
func TestDesktopSharing(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	path := filepath.Join(t.TempDir(), "中文文件.txt")
	content := bytes.Repeat([]byte("Go TwinDesk"), 10000)
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	prevSave, prevApply := saveIncoming, applyClip
	defer func() { saveIncoming = prevSave; applyClip = prevApply; clipEnabled.Store(false) }()
	received := make(chan []byte, 2)
	saveIncoming = func(tmp, name string) {
		data, err := os.ReadFile(tmp)
		os.Remove(tmp)
		releaseFile()
		if err != nil || name != filepath.Base(path) {
			t.Error(name, err)
		}
		received <- data
	}
	clipEnabled.Store(true)
	applyClip = func(_ *session, k int32, b []byte) {
		if k != clipText {
			t.Error(k)
		}
		received <- b
	}
	start := make(chan struct{}, 2)
	events := make(chan event, 1)
	s1 := session{ctx: ctx, extended: true}
	s2 := session{ctx: ctx, extended: true}
	s1.handle = func(ctx context.Context, in <-chan event, out chan<- event) error {
		start <- struct{}{}
		out <- event{motion, 38, -3}
		<-ctx.Done()
		return nil
	}
	s2.handle = func(ctx context.Context, in <-chan event, out chan<- event) error {
		start <- struct{}{}
		select {
		case e := <-in:
			events <- e
		case <-ctx.Done():
		}
		<-ctx.Done()
		return nil
	}
	done := make(chan error, 2)
	go func() { done <- s1.transfer(a) }()
	go func() { done <- s2.transfer(b) }()
	<-start
	<-start
	for _, kind := range []int32{fileName, clipText} {
		data := content
		if kind == fileName {
			data = []byte(path)
		}
		if !s1.sharing.Load().queue(kind, data) {
			t.Fatal("队列忙")
		}
		select {
		case got := <-received:
			if !bytes.Equal(content, got) {
				t.Fatal("内容不一致")
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	select {
	case e := <-events:
		if e != (event{motion, 38, -3}) {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancel()
	a.Close()
	b.Close()
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}
func TestTruncatedTransfer(t *testing.T) {
	for _, name := range []string{"../outside", "/root", "..", "a\\b", "C:example"} {
		if validName(name) {
			t.Error(name)
		}
	}
	var rx incoming
	if err := rx.read(event{fileName, 5, 0}, bytes.NewBufferString("a.txt")); err != nil {
		t.Fatal(err)
	}
	if rx.tmp == nil {
		t.Fatal("没有临时文件")
	}
	name := rx.tmp.Name()
	if err := rx.read(event{fileBlock, 3, 0}, bytes.NewBufferString("ab")); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	rx.clear()
	if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("临时文件未删除")
	}
}
