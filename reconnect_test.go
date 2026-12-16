package main

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"testing"
	"time"
)

// 本机真实 TLS 连接，第一次强制断网，第二次正常断开。只允许首次提示配对。
func TestReconnectAfterNetworkLoss(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AppData", root)
	t.Setenv("HOME", root)
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		t.Skipf("测试端口被占用: %v", err)
	}
	defer listener.Close()
	listener.SetDeadline(time.Now().Add(6 * time.Second))
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	cert, err := certificate()
	if err != nil {
		t.Fatal(err)
	}
	cfg := &tls.Config{NextProtos: []string{"twindesk/3"}, MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAnyClientCert, Certificates: []tls.Certificate{cert}}
	prompts := make(chan string, 4)
	makeLink := func(role string) *session {
		s := &session{ctx: ctx, confirm: make(chan struct{}, 1)}
		s.report = func(_ string, ask bool) {
			if ask {
				prompts <- role
				s.confirm <- struct{}{}
			}
		}
		return s
	}
	client := makeLink("client")
	server := makeLink("server")
	client.handle = func(ctx context.Context, in <-chan event, out chan<- event) error {
		out <- event{motion, 1, 2}
		<-ctx.Done()
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- client.run("127.0.0.1") }()
	for round := 0; round < 2; round++ {
		conn, err := listener.Accept()
		if err != nil {
			t.Fatal(err)
		}
		remote := tls.Server(conn, cfg)
		if err = server.pair(remote); err != nil {
			conn.Close()
			t.Fatal(err)
		}
		var buf [12]byte
		remote.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, err = io.ReadFull(remote, buf[:]); err != nil {
			t.Fatal(err)
		}
		if decodeFrame(&buf).Kind != motion {
			t.Fatal("未收到重连后的输入")
		}
		if round == 1 {
			event{Kind: goodbye}.encode(&buf)
			if _, err = remote.Write(buf[:]); err != nil {
				t.Fatal(err)
			}
		}
		conn.Close()
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("主动断开后仍在重试")
	}
	if len(prompts) != 2 {
		t.Fatalf("预期只首次双端确认，收到 %d 次", len(prompts))
	}
}
