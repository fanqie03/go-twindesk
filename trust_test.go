package main

import (
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"
)

// 首次连接必须两端确认；后续连接核对公钥；撤销后恢复手动验证。
func TestTrustLifecycle(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AppData", root)
	t.Setenv("HOME", root)
	a, err := certificate()
	if err != nil {
		t.Fatal(err)
	}
	b, err := certificate()
	if err != nil {
		t.Fatal(err)
	}
	pair := func(wantAsk bool, protocol string) {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		client, err := net.Dial("tcp4", listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		server, err := listener.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer server.Close()
		protos := []string{protocol, "twindesk/1"}
		peers := []*tls.Conn{tls.Client(client, &tls.Config{InsecureSkipVerify: true, NextProtos: protos, Certificates: []tls.Certificate{a}}), tls.Server(server, &tls.Config{NextProtos: protos, Certificates: []tls.Certificate{b}, ClientAuth: tls.RequestClientCert})}
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		results := make(chan error, 2)
		for i, c := range peers {
			s := &session{ctx: ctx, confirm: make(chan struct{}, 1)}
			if i == 0 {
				s.host = "127.0.0.1"
			}
			asked := false
			s.report = func(_ string, ask bool) {
				if ask {
					asked = true
					s.confirm <- struct{}{}
				}
			}
			go func() {
				err := s.pair(c)
				if err == nil && (s.multi != (protocol == "twindesk/4") || s.extended != (protocol == "twindesk/4" || protocol == "twindesk/3")) {
					t.Error("协商能力与协议版本不一致")
				}
				if err == nil && (asked != wantAsk || s.pinned == "" || (s.candidate != "")) {
					t.Error("信任状态未保存")
				}
				results <- err
			}()
		}
		for range peers {
			select {
			case err := <-results:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	pair(true, "twindesk/2")
	pair(false, "twindesk/4")
	pair(false, "twindesk/3")
	if err := forgetAll(); err != nil {
		t.Fatal(err)
	}
	pair(true, "twindesk/4")
}
