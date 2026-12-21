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

// 填满接收队列后再放行消费者，最后一帧后没有心跳或按键替它触发刷新。
func TestMotionTailWithoutHeartbeat(t *testing.T) {
	local, remote := net.Pipe()
	defer local.Close()
	defer remote.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	ready := make(chan int, 1)
	drain := make(chan struct{})
	peer := session{ctx: ctx}
	peer.handle = func(ctx context.Context, in <-chan event, out chan<- event) error {
		count := cap(in) + 1
		ready <- count
		select {
		case <-drain:
		case <-ctx.Done():
			return ctx.Err()
		}
		for total := 0; total < count; {
			select {
			case e := <-in:
				total += int(e.A)
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- peer.transfer(local) }()
	remote.SetWriteDeadline(time.Now().Add(time.Second))
	var frame [12]byte
	event{motion, 1, 0}.encode(&frame)
	for range <-ready {
		if _, err := remote.Write(frame[:]); err != nil {
			t.Fatal(err)
		}
	}
	close(drain)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("队列恢复后未收到最后一段位移")
	}
}

func TestInputBatchOrder(t *testing.T) {
	events := []event{{motion, 10, 1}, {motion, -10, -1}, {button, 2, 0}, {motion, 3, 0}, {button, 4, 0}}
	out := make(chan event, len(events))
	for _, e := range events {
		out <- e
	}
	var buf [4 * 12]byte
	frames := encodeInputBatch(buf[:], <-out, out)
	if len(frames) != len(buf) || len(out) != 1 {
		t.Fatal("输入批次超出缓冲区或遗漏事件")
	}
	for i, want := range events[:4] {
		if got := decodeFrame((*[12]byte)(frames[i*12:])); got != want {
			t.Fatalf("%d: %v != %v", i, got, want)
		}
	}
	if <-out != events[4] {
		t.Fatal("鼠标释放顺序错误")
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
