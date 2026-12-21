//go:build linux && !android

package main

import (
	"context"
	"slices"
	"testing"
)

func TestXTestReceive(t *testing.T) {
	// 用调用记录代替真实 X 连接，覆盖协议帧到 XTest 的转换和断线释放。
	var keys, buttons [][2]int32
	var moves [][2]int32
	api := &xTestAPI{
		key: func(_ uintptr, code uint32, down int32, _ uintptr) int32 {
			keys = append(keys, [2]int32{int32(code), down})
			return 1
		},
		button: func(_ uintptr, code uint32, down int32, _ uintptr) int32 {
			buttons = append(buttons, [2]int32{int32(code), down})
			return 1
		},
		motion: func(_ uintptr, dx, dy int32, _ uintptr) int32 {
			moves = append(moves, [2]int32{dx, dy})
			return 1
		},
		flush: func(uintptr) int32 { return 1 },
	}
	events := []event{
		{motion, 1, 1}, {enter, 0, padMode}, {motion, -3, 5}, {key, 'A', 0}, {leave, 0, 0},
		{button, 2, 0}, {enter, 0, padMode}, {button, 2048, 120}, {button, 4096, -120},
		{button, 8, 0}, {button, 16, 0}, {button, 128, 2}, {key, 0x7b, 0},
	}
	in := make(chan event, len(events))
	for _, e := range events {
		in <- e
	}
	close(in)
	if err := linuxReceive(context.Background(), in, nil, &xTestInput{api: api}, nil); err == nil {
		t.Fatal("输入通道关闭后应结束会话")
	}
	if !slices.Equal(moves, [][2]int32{{-3, 5}}) {
		t.Errorf("移动 %v", moves)
	}
	if !slices.Equal(keys, [][2]int32{{38, 1}, {38, 0}, {96, 1}, {96, 0}}) {
		t.Errorf("键盘 %v", keys)
	}
	if !slices.Equal(buttons, [][2]int32{{4, 1}, {4, 0}, {6, 1}, {6, 0}, {3, 1}, {3, 0}, {9, 1}, {9, 0}}) {
		t.Errorf("鼠标 %v", buttons)
	}
}

func TestLinuxReturnEdges(t *testing.T) {
	size := point{1199, 799}
	for side := right; side <= top; side++ {
		entry := side.opposite()
		start := entry.position(32768, 8, size)
		edgePos := entry.position(32768, 0, size)
		delta := edgePos.sub(start)
		var pos point
		api := &xTestAPI{
			geometry: func(_, _ uintptr, _ *uintptr, _, _ *int32, w, h, _, _ *uint32) int32 { *w, *h = 1200, 800; return 1 },
			pointer:  func(_, _ uintptr, _, _ *uintptr, x, y, _, _ *int32, _ *uint32) int32 { *x, *y = pos.x, pos.y; return 1 },
			absolute: func(_ uintptr, _ int32, x, y int32, _ uintptr) int32 { pos = point{x, y}; return 1 },
			button:   func(uintptr, uint32, int32, uintptr) int32 { return 1 },
			flush:    func(uintptr) int32 { return 1 },
		}
		device := &xTestInput{api: api}
		in, out := make(chan event, 10), make(chan event, 10)
		in <- event{enter, 32768, int32(side)}
		in <- event{button, 2, 0}
		in <- event{motion, delta.x, delta.y}
		in <- event{button, 4, 0}
		// 拖动到边缘后，沿边移动不能触发返回。再次向外才交还控制。
		along := entry.xy(0, 42)
		in <- event{motion, along.x, along.y}
		in <- event{motion, delta.x, delta.y}
		in <- event{motion, 100, 100}
		close(in)
		linuxReceive(context.Background(), in, out, device, nil)
		want := edgePos.add(along)
		if pos != want || len(out) != 1 || <-out != (event{leave, entry.ratio(want, size), 0}) {
			t.Fatalf("方向 %d 返回错误，落点 %v，期望 %v", side, pos, want)
		}
	}
}

func TestLinuxSoftwareCursor(t *testing.T) {
	var moves []point
	var maps, hides, raises, queries int
	marker := &cursorMarker{
		geometry: func(_, _ uintptr, _ *uintptr, _, _ *int32, w, h, _, _ *uint32) int32 {
			queries++
			*w, *h = 1999, 999
			return 1
		},
		move:         func(_, _ uintptr, x, y int32) int32 { moves = append(moves, point{x, y}); return 1 },
		mapRaised:    func(uintptr, uintptr) int32 { maps++; return 1 },
		raise:        func(uintptr, uintptr) int32 { raises++; return 1 },
		unmap:        func(uintptr, uintptr) int32 { hides++; return 1 },
		syncDisplay:  func(uintptr, int32) int32 { return 1 },
		closeDisplay: func(uintptr) int32 { return 1 },
	}
	size := point{999, 499}
	marker.show(point{8, 0}, size)
	marker.show(point{20, 5}, size)
	marker.hide()
	marker.show(point{8, 499}, size)
	marker.hide()
	if !slices.Equal(moves, []point{{16, 0}, {40, 10}, {16, 998}}) || marker.visible || maps != 2 || hides != 2 || queries != 2 || raises != 0 {
		t.Fatalf("光标轨迹 %v，显示 %d 隐藏 %d 查询 %d 置顶 %d", moves, maps, hides, queries, raises)
	}

	// 模拟虚拟机的显示服务器还没画完第一帧。输入端应能继续提交位置，
	// 绘制恢复时直接显示最后一个落点，不会从队头重放几百帧旧坐标。
	blocked, resume := make(chan struct{}), make(chan struct{})
	moves = nil
	marker.syncDisplay = func(uintptr, int32) int32 {
		if len(moves) == 1 {
			close(blocked)
			<-resume
		}
		return 1
	}
	painter := startCursorPainter(marker)
	painter.show(point{8, 0}, size)
	<-blocked
	for i := int32(9); i <= 999; i++ {
		painter.show(point{i, 1}, size)
	}
	close(resume)
	painter.close()
	if !slices.Equal(moves, []point{{16, 0}, {1998, 2}}) {
		t.Fatalf("恢复后重放了旧坐标 %v", moves)
	}
}

func TestLinuxCursorBurst(t *testing.T) {
	// 连续移动逐条注入，保留按下、松开和转向的位置。
	var pos point
	var moves, clicks []point
	api := &xTestAPI{
		geometry: func(_, _ uintptr, _ *uintptr, _, _ *int32, w, h, _, _ *uint32) int32 { *w, *h = 1920, 1080; return 1 },
		pointer:  func(_, _ uintptr, _, _ *uintptr, x, y, _, _ *int32, _ *uint32) int32 { *x, *y = pos.x, pos.y; return 1 },
		absolute: func(_ uintptr, _ int32, x, y int32, _ uintptr) int32 {
			pos = point{x, y}
			moves = append(moves, pos)
			return 1
		},
		button: func(uintptr, uint32, int32, uintptr) int32 { clicks = append(clicks, pos); return 1 },
		flush:  func(uintptr) int32 { return 1 },
	}
	in := make(chan event, 80)
	in <- event{enter, 0, int32(right)}
	for range 64 {
		in <- event{motion, 2, 1}
	}
	in <- event{button, 2, 0}
	in <- event{motion, 5, 0}
	in <- event{motion, -4, 0}
	in <- event{button, 4, 0}
	close(in)
	linuxReceive(context.Background(), in, nil, &xTestInput{api: api}, nil)
	want := []point{{8, 0}}
	for i := int32(1); i <= 64; i++ {
		want = append(want, point{8 + i*2, i})
	}
	want = append(want, point{141, 64}, point{137, 64})
	if !slices.Equal(moves, want) || !slices.Equal(clicks, []point{{136, 64}, {137, 64}}) {
		t.Fatalf("批量位移 %v，点击位置 %v", moves, clicks)
	}
}
