package main

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

// 模拟四台独立接收机，断开其中一台后确认其他方向的输入不会串线。
func TestConcurrentPeers(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var remotes [4]net.Conn
	var finished [4]chan error
	for i := range remotes {
		local, remote := net.Pipe()
		defer local.Close()
		defer remote.Close()
		remote.SetDeadline(time.Now().Add(3 * time.Second))
		remotes[i] = remote
		done := make(chan error, 1)
		finished[i] = done
		s := session{ctx: ctx, direction: edge(i)}
		s.handle = func(ctx context.Context, in <-chan event, out chan<- event) error {
			for {
				select {
				case <-ctx.Done():
					return nil
				case e := <-in:
					out <- event{enter, e.A, int32(s.direction)}
				}
			}
		}
		go func() { done <- s.transfer(local) }()
	}
	for round := 0; round < 2; round++ {
		for i, remote := range remotes {
			if remote == nil {
				continue
			}
			var frame [12]byte
			expected := event{enter, int32(i + 10*round), int32(i)}
			event{leave, expected.A, 0}.encode(&frame)
			if _, err := remote.Write(frame[:]); err != nil {
				t.Fatal(err)
			}
			for {
				if _, err := io.ReadFull(remote, frame[:]); err != nil {
					t.Fatal(err)
				}
				got := decodeFrame(&frame)
				if got.Kind == heartbeat {
					continue
				}
				if got != expected {
					t.Fatalf("方向 %d: %v", i, got)
				}
				break
			}
		}
		if round == 0 {
			remotes[left].Close()
			remotes[left] = nil
			select {
			case <-finished[left]:
			case <-ctx.Done():
				t.Fatal("未释放断开的会话")
			}
		}
	}
}
