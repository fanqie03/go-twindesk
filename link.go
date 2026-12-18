package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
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

var errLocalInput = errors.New("本机输入服务不可用")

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
