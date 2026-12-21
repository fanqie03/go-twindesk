package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"sync/atomic"
)

// 每次重连单独发布不可变快照，旧连接退出时的迟到消息不能覆盖新布局。
type displayKey struct{}
type displayLink struct {
	identity      string
	offline       atomic.Bool
	local, remote atomic.Pointer[screens]
	route         atomic.Pointer[route]
	changed       func()
	reconfigured  chan struct{}
}

var enumerateScreens func() screens

func displayContext(ctx context.Context) *displayLink {
	v, _ := ctx.Value(displayKey{}).(*displayLink)
	return v
}

func (l *displayLink) publish(dst *atomic.Pointer[screens], list screens) bool {
	prev := dst.Load()
	if prev != nil && slices.Equal(*prev, list) {
		return false
	}
	// 每秒心跳都会检查显示器。只有布局变化时才为不可变快照分配切片头。
	snapshot := list
	dst.Store(&snapshot)
	// 变化通知只负责唤醒接收端。合并重复通知，始终读取最新快照。
	if prev != nil {
		select {
		case l.reconfigured <- struct{}{}:
		default:
		}
	}
	if l.changed != nil {
		l.changed()
	}
	return true
}

// v4 在 12 字节头后发送固定宽度的显示器列表，首项为主屏。数量在分配前校验。
func writeScreens(w io.Writer, list screens) error {
	var header [12]byte
	event{displayLayout, int32(len(list)), 0}.encode(&header)
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	return binary.Write(w, binary.LittleEndian, list)
}

func readScreens(r io.Reader, count int32) (screens, error) {
	invalid := errors.New("无效显示器布局")
	if count < 1 || count > maxScreens {
		return nil, invalid
	}
	list := make(screens, count)
	if err := binary.Read(r, binary.LittleEndian, list); err != nil {
		return nil, err
	}
	for i, m := range list {
		if m.W < 2 || m.H < 2 || m.W > 65536 || m.H > 65536 || m.Scale < 1 || m.Scale > 1600 || m.X < -1<<20 || m.X > 1<<20 || m.Y < -1<<20 || m.Y > 1<<20 {
			return nil, invalid
		}
		for _, n := range list[:i] {
			if m.ID == n.ID || m.overlaps(n) {
				return nil, invalid
			}
		}
	}
	return list, nil
}

// 镜像屏共享指针坐标，只上报一次。主屏优先保留。
func (s screens) normalized() screens {
	result := s[:0]
	for _, m := range s {
		if m.W >= 2 && m.H >= 2 && !blocked(result, screens{m}, point{}) {
			result = append(result, m)
		}
	}
	return result[:min(len(result), maxScreens)]
}

type route struct {
	local, remote *screens
	offset        point
	whole         bool
	paths         []passage
}

func newRoute(a, b *screens, offset point, whole bool) *route {
	return &route{a, b, offset, whole, passages(*a, *b, offset, whole)}
}
