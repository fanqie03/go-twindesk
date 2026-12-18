package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"strconv"
	"sync/atomic"
	"time"
)

// TCP 用于加密会话，UDP 同号端口用于局域网发现。
const port = 24808
const (
	heartbeat int32 = iota
	enter
	motion
	button
	key
	leave
	character
	goodbye
	displayLayout
	placeScreens
	placeWhole
	enterScreen
	leaveScreen
)

const padMode int32 = -1

var errLocalInput = errors.New("本机输入服务不可用")

// enter 的 A 为沿边位置（0~65535），B 为方向；motion 的 A/B 为有符号位移。
type event struct{ Kind, A, B int32 }

type session struct {
	sharing           atomic.Pointer[exchange]
	extended, multi   bool
	displays          atomic.Pointer[displayLink]
	onScreens         func()
	position          atomic.Int32
	stopped           atomic.Bool
	pinned, candidate string
	host              string
	// 配对完成后交由平台实现处理，网络层独立管理每个连接的心跳与取消。
	handle    func(context.Context, <-chan event, chan<- event) error
	direction edge
	ctx       context.Context
	cancel    context.CancelFunc
	confirm   chan struct{}
	report    func(string, bool)
	latency   func(time.Duration)
}

func certificate() (tls.Certificate, error) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &private.PublicKey, private)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: private}, err
}

func (s *session) open(host string) (net.Conn, error) {
	if host != "" {
		d := net.Dialer{Timeout: 6 * time.Second}
		return d.DialContext(s.ctx, "tcp4", net.JoinHostPort(host, strconv.Itoa(port)))
	}
	l, err := net.Listen("tcp4", ":"+strconv.Itoa(port))
	if err != nil {
		return nil, err
	}
	defer l.Close()
	defer context.AfterFunc(s.ctx, func() { l.Close() })()
	// Accept 返回后立即停止公告，避免其他主控继续尝试连接。
	waiting, stop := context.WithCancel(s.ctx)
	defer stop()
	go announce(waiting)
	s.report("等待主控机连接", false)
	return l.Accept()
}

func (s *session) runOnce(host string) error {
	raw, err := s.open(host)
	if err != nil {
		return err
	}
	defer raw.Close()
	stopHandshake := context.AfterFunc(s.ctx, func() { raw.Close() })
	defer stopHandshake()
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, NextProtos: []string{"twindesk/1"}}
	cert, err := identityCertificate()
	if err == nil {
		cfg.NextProtos = []string{"twindesk/2", "twindesk/1"}
		if desktopSharing {
			cfg.NextProtos = append([]string{"twindesk/3"}, cfg.NextProtos...)
			if enumerateScreens != nil {
				cfg.NextProtos = append([]string{"twindesk/4"}, cfg.NextProtos...)
			}
		}
		cfg.Certificates = []tls.Certificate{cert}
	} else if s.pinned != "" {
		return err
	}
	var c *tls.Conn
	if host == "" {
		if err != nil {
			cert, err = certificate()
			if err != nil {
				return err
			}
			cfg.Certificates = []tls.Certificate{cert}
		}
		cfg.ClientAuth = tls.RequestClientCert
		c = tls.Server(raw, cfg)
	} else {
		// 使用临时自签证书，两端人工核对本次 TLS 会话导出的校验码。
		cfg.InsecureSkipVerify = true
		c = tls.Client(raw, cfg)
	}
	if err = s.pair(c); err != nil {
		return err
	}
	stopHandshake()
	s.report("已连接  ·  "+raw.RemoteAddr().String(), false)
	err = s.transfer(c)
	if s.ctx.Err() != nil && s.pinned != "" {
		var buf [12]byte
		event{Kind: goodbye}.encode(&buf)
		c.SetWriteDeadline(time.Now().Add(350 * time.Millisecond))
		c.Write(buf[:])
	}
	return err
}

func (s *session) pair(c *tls.Conn) error {
	c.SetDeadline(time.Now().Add(8 * time.Second))
	if err := c.HandshakeContext(s.ctx); err != nil {
		return err
	}
	state := c.ConnectionState()
	s.multi = state.NegotiatedProtocol == "twindesk/4"
	s.extended = s.multi || state.NegotiatedProtocol == "twindesk/3"
	if s.extended || state.NegotiatedProtocol == "twindesk/2" {
		ok, err := s.verifyPeer(c, state)
		if err != nil {
			return err
		}
		if ok {
			return c.SetDeadline(time.Time{})
		}
	} else if s.pinned != "" || state.NegotiatedProtocol != "twindesk/1" {
		return errors.New("协议版本不匹配")
	}
	code, err := state.ExportKeyingMaterial("EXPORTER-TwinDesk-v1", nil, 4)
	if err != nil {
		return err
	}
	s.report(fmt.Sprintf("核对两端校验码    %X  %X", code[:2], code[2:]), true)
	c.SetDeadline(time.Now().Add(time.Minute))
	select {
	case <-s.ctx.Done():
		return s.ctx.Err()
	case <-time.After(time.Minute):
		return errors.New("配对超时")
	case <-s.confirm:
	}
	s.report("等待对方确认", false)
	if _, err = c.Write([]byte{1}); err != nil {
		return err
	}
	var ack [1]byte
	if _, err = io.ReadFull(c, ack[:]); err != nil {
		return err
	}
	if ack[0] != 1 {
		return errors.New("配对失败")
	}
	if err := s.remember(); err != nil {
		return err
	}
	return c.SetDeadline(time.Time{})
}

// 每秒心跳，连续 4 秒收不到数据即释放控制。读写各自复用一个固定长度帧。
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
	// 较小的接收队列限制输入积压；鼠标位移可合并，按键事件仍按序保留。
	in := make(chan event, 64)
	echo := make(chan event, 4)
	var pingSequence atomic.Int32
	var pendingPing atomic.Int32
	var pingSent atomic.Int64
	go func() {
		defer cancel()
		var buf [12]byte
		rx := incoming{peer: s}
		var pending event
		var pendingMotion bool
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
				if pendingMotion {
					select {
					case in <- pending:
						pendingMotion = false
					default:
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
			// 原生桥接处理速度可能低于鼠标采样速度。队列满时把连续位移累加，
			// 避免旧坐标排队造成越来越高的操作延迟；按钮和按键前必须先送出位移，
			// 因而点击顺序与拖动语义仍保持不变。
			if e.Kind == motion {
				if pendingMotion {
					pending.A += e.A
					pending.B += e.B
				} else {
					pending = e
					pendingMotion = true
				}
				select {
				case in <- pending:
					pendingMotion = false
				default:
				}
				continue
			}
			if pendingMotion {
				select {
				case in <- pending:
					pendingMotion = false
				case <-ctx.Done():
					return
				}
			}
			if e.Kind != heartbeat {
				select {
				case in <- e:
				case <-ctx.Done():
					return
				}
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
		var buf [12]byte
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
			e.encode(&buf)
			c.SetWriteDeadline(time.Now().Add(8 * time.Second))
			if _, err := c.Write(buf[:]); err != nil {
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

// 保持旧版 12 字节小端协议，显式编解码避开每次鼠标移动的反射和临时分配。
func (e event) encode(buf *[12]byte) {
	binary.LittleEndian.PutUint32(buf[:4], uint32(e.Kind))
	binary.LittleEndian.PutUint32(buf[4:8], uint32(e.A))
	binary.LittleEndian.PutUint32(buf[8:], uint32(e.B))
}
func decodeFrame(buf *[12]byte) event {
	return event{int32(binary.LittleEndian.Uint32(buf[:4])), int32(binary.LittleEndian.Uint32(buf[4:8])), int32(binary.LittleEndian.Uint32(buf[8:]))}
}
