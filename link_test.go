package main

import (
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"
)

func TestPairRequiresBothConfirmations(t *testing.T) {
	cert, err := certificate()
	if err != nil {
		t.Fatal(err)
	}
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
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	protocols := []string{"twindesk/1"}
	peers := []*tls.Conn{tls.Client(client, &tls.Config{InsecureSkipVerify: true, NextProtos: protocols}), tls.Server(server, &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: protocols})}
	codes := make(chan string, 2)
	results := make(chan error, 2)
	confirm := []chan struct{}{make(chan struct{}), make(chan struct{})}
	for i, peer := range peers {
		s := session{ctx: ctx, confirm: confirm[i], report: func(msg string, ask bool) {
			if ask {
				codes <- msg
			}
		}}
		go func() { results <- s.pair(peer) }()
	}
	readCode := func() string {
		select {
		case code := <-codes:
			return code
		case err := <-results:
			t.Fatalf("early result %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return ""
	}
	if readCode() != readCode() {
		t.Fatal("different codes")
	}
	close(confirm[0])
	select {
	case err := <-results:
		t.Fatalf("one-sided pairing %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(confirm[1])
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
func TestRelease(t *testing.T) {
	for _, down := range []event{{key, 162, 0}, {key, 163, 1}, {button, 2, 0}, {button, 8, 0}, {button, 32, 0}, {button, 128, 2}} {
		up, ok := releaseFor(down)
		again, _ := releaseFor(up)
		if !ok || up == down || up != again {
			t.Errorf("release %v -> %v -> %v", down, up, again)
		}
	}
}
