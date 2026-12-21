package main

import (
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"time"
)

// 每秒心跳，连续 12 秒收不到完整帧即释放控制。
func (s *session) transfer(c net.Conn) error {
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	var displays *displayLink
	if s.multi {
		displays = &displayLink{identity: s.pinned, changed: s.onScreens, reconfigured: make(chan struct{}, 1)}
		s.displays.Store(displays)
		defer func() {
			// 退避重连期间保留最后一份几何快照，画布可显示离线位置。
			displays.offline.Store(true)
			if s.onScreens != nil {
				s.onScreens()
			}
		}()
		ctx = context.WithValue(ctx, displayKey{}, displays)
	} else if s.displays.Swap(nil) != nil && s.onScreens != nil {
		s.onScreens()
	}
	var parts chan payload
	extended := s.extended
	if extended {
		parts = make(chan payload, 2)
		x := &exchange{ctx: ctx, parts: parts, token: make(chan struct{}, 1)}
		s.sharing.Store(x)
		defer s.sharing.Store(nil)
	}
	out := make(chan event, 512)
	// 消费端腾出位置就立即交付，避免最后一段位移滞留至下次心跳。
	in := make(chan event, 64)
	echo := make(chan event, 4)
	var pingSequence atomic.Int32
	var pendingPing atomic.Int32
	var pingSent atomic.Int64
	go func() {
		defer cancel()
		var buf [12]byte
		rx := incoming{peer: s}
		defer rx.clear()
		for {
			// 手机 Wi-Fi 在省电切换或信号重传时可能短暂静默；容忍瞬时抖动，
			// 连续 12 秒收不到任何完整帧仍视为断线并交给可信身份重连逻辑。
			c.SetReadDeadline(time.Now().Add(12 * time.Second))
			if _, err := io.ReadFull(c, buf[:]); err != nil {
				return
			}
			e := decodeFrame(&buf)
			if e.Kind == heartbeat {
				// 心跳的 B=0 为探测，B=1 为回显。旧版本仍会忽略载荷，保持帧格式兼容。
				if e.B == 0 {
					e.B = 1
					// 回显也交给唯一写协程，不能插入布局或文件的帧头和载荷之间。
					select {
					case echo <- e:
					case <-ctx.Done():
						return
					}
				} else if e.B == 1 && e.A == pendingPing.Load() {
					if sent := pingSent.Load(); sent != 0 && s.latency != nil {
						s.latency(time.Since(time.Unix(0, sent)))
					}
				}
				continue
			}
			if e.Kind == displayLayout {
				if displays == nil {
					return
				}
				list, err := readScreens(c, e.A)
				if err != nil {
					return
				}
				displays.publish(&displays.remote, list)
				continue
			}
			if extended && e.Kind >= clipText {
				if err := rx.read(e, c); err != nil {
					return
				}
				continue
			}
			if e.Kind == goodbye {
				s.stopped.Store(true)
				return
			}
			select {
			case in <- e:
			case <-ctx.Done():
				return
			}
		}
	}()
	writerDone := make(chan struct{})
	// 等待最后一帧写完再发 goodbye，避免在布局或文件载荷中间断开。
	defer func() { cancel(); <-writerDone }()
	go func() {
		defer close(writerDone)
		defer cancel()
		refresh := func() bool {
			if displays == nil {
				return true
			}
			list := enumerateScreens()
			if len(list) == 0 {
				return false
			}
			if displays.publish(&displays.local, list) {
				c.SetWriteDeadline(time.Now().Add(8 * time.Second))
				return writeScreens(c, list) == nil
			}
			return true
		}
		if !refresh() {
			return
		}
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		var buf [32 * 12]byte
		for {
			var e event
			var data []byte
			ping := false
			select {
			case <-ctx.Done():
				return
			case part := <-parts:
				data = part.data
				e = event{Kind: part.kind, A: int32(len(data))}
			case e = <-echo:
			case e = <-out:
			case <-tick.C:
				ping = true
			}
			if ping {
				if !refresh() {
					return
				}
				seq := pingSequence.Add(1)
				pendingPing.Store(seq)
				pingSent.Store(time.Now().UnixNano())
				e = event{Kind: heartbeat, A: seq}
			}
			frames := encodeInputBatch(buf[:], e, out)
			c.SetWriteDeadline(time.Now().Add(8 * time.Second))
			if _, err := c.Write(frames); err != nil {
				return
			}
			if len(data) > 0 {
				if _, err := c.Write(data); err != nil {
					return
				}
			}
		}
	}()
	if err := s.handle(ctx, in, out); err != nil {
		return errors.Join(errLocalInput, err)
	}
	return nil
}

// 只取已经排队的输入，共用一次 TLS 写入。保留逐帧轨迹，快速折返时也能判断越界。
// out 只有写协程消费，按快照取出一批后重新调度心跳与共享载荷。
func encodeInputBatch(buf []byte, first event, out <-chan event) []byte {
	first.encode((*[12]byte)(buf))
	used := 12
	if first.Kind == motion {
		count := min(len(out), len(buf)/12-1)
		for range count {
			next := <-out
			next.encode((*[12]byte)(buf[used:]))
			used += 12
		}
	}
	return buf[:used]
}
