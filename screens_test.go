//go:build windows

package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"slices"
	"testing"
	"time"
	"unsafe"
)

func TestParkedMouseInput(t *testing.T) {
	defer physicalCoordinates()()
	var mouse rawMouse
	if unsafe.Sizeof(mouse) != 48 || unsafe.Offsetof(mouse.delta) != 36 {
		t.Fatal("RAWMOUSE 布局错误")
	}
	out := make(chan event, 3)
	c := capture{out: out}
	// 验证真实的消息窗口和注册生命周期，测试期间不限制桌面光标。
	for range 2 {
		if err := c.pointer.listen(); err != nil {
			t.Fatal(err)
		}
		window := c.pointer.window
		c.pointer.release()
		if alive, _, _ := user.NewProc("IsWindow").Call(window); alive != 0 {
			t.Fatal("原始输入窗口未释放")
		}
	}
	c.forwardMouse(rawMouse{})
	c.forwardMouse(rawMouse{delta: point{12, -3}})
	c.forwardMouse(rawMouse{delta: point{-5, 7}})
	if len(out) != 2 || <-out != (event{motion, 12, -3}) || <-out != (event{motion, -5, 7}) {
		t.Fatal("边缘向外移动和折返应独立于本机光标坐标")
	}
}

func TestCrossingKeepsExitPixel(t *testing.T) {
	local := screens{{1, 0, 0, 1920, 1080, 100}}
	remote := screens{{2, 0, 0, 1280, 720, 100}}
	var link displayLink
	link.local.Store(&local)
	link.remote.Store(&remote)
	for d := right; d <= top; d++ {
		link.route.Store(newRoute(&local, &remote, centered(local, remote, d), true))
		pos := d.inset(local[0], 123, 0)
		armed := true
		trip, ok := link.crossingAt(pos, d, &armed)
		if !ok || trip.home != pos || trip.returned(event{Kind: leave}) != pos {
			t.Fatalf("方向 %d 未保留离开位置 %v: %+v", d, pos, trip)
		}
		if trip.returned(event{leaveScreen, 22, 33}) != (point{22, 33}) {
			t.Fatal("正常返回应按副屏离开位置映射")
		}
	}
}

func TestQueuedDrag(t *testing.T) {
	local := screens{{1, 0, 0, 1920, 1080, 100}}
	target := pointerTarget{layout: local, activeRoute: newRoute(&local, &local, point{-1920, 0}, false)}
	in := make(chan event, 64)
	var positions []point
	set := func(p point) { positions = append(positions, p) }
	// 模拟接收端短暂停顿，拖动时先撞到左边界、折返，再松开按键。
	for range 10 {
		in <- event{motion, -2, 0}
	}
	in <- event{motion, 8, 0}
	up := event{button, 4, 0}
	in <- up
	in <- event{motion, -12, 0}
	in <- event{motion, 15, 0}
	next, returned := target.moveBatch(point{14, 300}, <-in, in, true, set)
	if !slices.Equal(positions, []point{{0, 300}, {8, 300}}) || next != up || returned != (event{}) || len(in) != 2 {
		t.Fatalf("拖动轨迹或释放顺序错误: %v %v %v", positions, next, returned)
	}
	_, returned = target.moveBatch(positions[1], <-in, in, false, set)
	if returned.Kind != leaveScreen || len(in) != 1 {
		t.Fatalf("松开后越界未立即返回: %v", returned)
	}
}

func TestMotionBurst(t *testing.T) {
	target := pointerTarget{size: point{1919, 1079}, entry: left}
	in := make(chan event, 64)
	for range cap(in) {
		in <- event{motion, 3, 1}
	}
	pos := point{10, 20}
	calls := 0
	for len(in) > 0 {
		target.moveBatch(pos, <-in, in, true, func(p point) {
			pos = p
			calls++
		})
	}
	if pos != (point{202, 84}) || calls != 4 {
		t.Fatalf("64 帧连续位移落点 %v，系统移动次数 %d", pos, calls)
	}
}

func TestMonitorPassages(t *testing.T) {
	a := screens{{1, 0, 0, 2560, 1440, 125}, {2, -1920, 360, 1920, 1080, 100}}
	b := screens{{1, 0, 0, 1920, 1080, 200}, {2, 0, -1080, 1920, 1080, 100}}
	offset := point{-3840, 900}
	l := &displayLink{}
	l.local.Store(&a)
	l.remote.Store(&b)
	l.route.Store(newRoute(&a, &b, offset, false))
	armed := true
	// 主屏左边的上段没有邻接，下段是内部接缝。两者均不可切换。
	for _, p := range []point{{0, 100}, {0, 540}, {-1919, 400}, {-1920, 359}} {
		if _, ok := l.crossingAt(p, left, &armed); ok {
			t.Fatal("误触发", p)
		}
	}
	for _, y := range []int32{360, 899, 900, 1439} {
		trip, ok := l.crossingAt(point{-1920, y}, left, &armed)
		if !ok || trip.entry != (event{enterScreen, 1911, y - 900}) || trip.home != (point{-1920, y}) {
			t.Fatalf("进入 %d: %+v", y, trip)
		}
		back, ok := returnThrough(passages(b, a, point{3840, -900}, false), point{1911, y - 900}, point{1924, y - 900})
		if !ok || back != (point{-1896, y}) {
			t.Fatalf("返回 %d: %v", y, back)
		}
	}
	if got := b.constrain(point{40, 1}, point{40, -7}); got != (point{40, -7}) {
		t.Fatal("内部跨屏", got)
	}
	if got := a.constrain(point{5, 10}, point{-10, 12}); got != (point{0, 12}) {
		t.Fatal("桌面空洞", got)
	}
	l.remote.Store(&a)
	if _, ok := l.crossingAt(point{-1920, 400}, left, &armed); ok {
		t.Fatal("热插拔后使用了旧通道")
	}
}

func TestPartialAndWhole(t *testing.T) {
	a := screens{{1, 0, 0, 2560, 1440, 100}}
	b := screens{{1, 0, 0, 1920, 1080, 100}}
	for d := right; d <= top; d++ {
		offset := centered(a, b, d)
		paths := passages(a, b, offset, false)
		if len(paths) != 1 || paths[0].side != d {
			t.Fatal(d, paths)
		}
		p := paths[0]
		if _, ok := returnThrough(paths, d.inset(a[0], p.start-1, 3), d.inset(a[0], p.start-1, 0)); ok {
			t.Fatal("越过非相接区段", d)
		}
		if got := p.landing(p.start, 8); got != d.opposite().inset(b[0], 0, 8) {
			t.Fatal("相接起点", got)
		}
		whole := passages(a, b, offset, true)[0]
		_, _, end := d.side(a[0])
		_, _, targetEnd := d.side(b[0])
		if whole.start != 0 || whole.end != end || whole.landing(end-1, 8) != d.opposite().inset(b[0], targetEnd-1, 8) {
			t.Fatal("整边缩放", whole)
		}
	}
	// 同一边同时相接两块屏时，整边开关不能让两条通道互相覆盖。
	b = append(b, monitor{2, 0, 1080, 1920, 1080, 100})
	if paths := passages(a, b, point{2560, 0}, true); len(paths) != 2 || paths[0].end != 1080 || paths[1].start != 1080 {
		t.Fatal(paths)
	}
}

func TestSnapAndRemember(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AppData", root)
	t.Setenv("HOME", root)
	a := screens{{1, 0, 0, 1920, 1080, 125}}
	b := screens{{1, 0, 0, 1280, 720, 100}}
	occupied := screens{{1, 1920, 0, 800, 480, 100}}
	pos, ok := snap(a, b, occupied, point{1910, 400})
	if !ok || pos != (point{1920, 480}) {
		t.Fatal(pos)
	}
	l := &displayLink{identity: "device-a"}
	l.local.Store(&a)
	l.remote.Store(&b)
	if err := l.save(newRoute(&a, &b, pos, true)); err != nil {
		t.Fatal(err)
	}
	if r := l.restore(left, nil, true); r.offset != pos || !r.whole {
		t.Fatal(r)
	}
	l.identity = "device-b"
	if r := l.restore(left, nil, true); r.offset != centered(a, b, left) || r.whole {
		t.Fatal("不同身份共享配置", r)
	}
}

func TestDisplayFrame(t *testing.T) {
	list := screens{{1, 0, 0, 1920, 1080, 125}, {2, -1080, -400, 1080, 1920, 150}}
	var buf bytes.Buffer
	var header [12]byte
	if err := writeScreens(&buf, list); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(&buf, header[:]); err != nil || decodeFrame(&header) != (event{displayLayout, 2, 0}) || buf.Len() != 48 {
		t.Fatal("布局帧长度")
	}
	payload := buf.Bytes()
	got, err := readScreens(&buf, 2)
	if err != nil || !slices.Equal(got, list) {
		t.Fatal(got, err)
	}
	for _, count := range []int32{-1, 0, 9} {
		if _, err := readScreens(bytes.NewReader(payload), count); err == nil {
			t.Fatal(count)
		}
	}
	if _, err := readScreens(bytes.NewReader(payload[:47]), 2); err == nil {
		t.Fatal("截断帧")
	}
	copy(payload[24:], payload[:24])
	if _, err := readScreens(bytes.NewReader(payload), 2); err == nil {
		t.Fatal("重复显示器")
	}
}

// 常驻连接每秒检查一次屏幕，未变化的布局应复用已经发布的快照。
func TestUnchangedDisplayAllocations(t *testing.T) {
	var link displayLink
	list := screens{{1, 0, 0, 1920, 1080, 100}}
	link.publish(&link.local, list)
	initial := link.local.Load()
	allocs := testing.AllocsPerRun(10000, func() {
		link.publish(&link.local, list)
	})
	if allocs != 0 || link.local.Load() != initial {
		t.Fatalf("未变化的布局每次检查分配 %g 次", allocs)
	}
}

// 走真实分帧与心跳队列，验证布局刷新先于后续输入且不会流入输入事件队列。
func TestDisplayTransfer(t *testing.T) {
	original := enumerateScreens
	enumerateScreens = func() screens { return screens{{1, 0, 0, 1920, 1080, 100}} }
	defer func() { enumerateScreens = original }()
	local, remote := net.Pipe()
	defer local.Close()
	defer remote.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	remote.SetDeadline(time.Now().Add(3 * time.Second))
	peer := session{ctx: ctx, multi: true, extended: true}
	result := make(chan bool, 1)
	peer.handle = func(ctx context.Context, in <-chan event, out chan<- event) error {
		select {
		case <-ctx.Done():
			return nil
		case e := <-in:
			list := displayContext(ctx).remote.Load()
			result <- list != nil && len(*list) == 2 && e == (event{enterScreen, 8, -60})
		}
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- peer.transfer(local) }()
	var frame [12]byte
	if _, err := io.ReadFull(remote, frame[:]); err != nil {
		t.Fatal(err)
	}
	h := decodeFrame(&frame)
	if h.Kind != displayLayout {
		t.Fatal(h)
	}
	if _, err := readScreens(remote, h.A); err != nil {
		t.Fatal(err)
	}
	list := screens{{1, 0, 0, 1920, 1080, 100}, {2, 0, -1080, 1920, 1080, 100}}
	for i := 1; i <= 2; i++ {
		if err := writeScreens(remote, list[:i]); err != nil {
			t.Fatal(err)
		}
	}
	event{enterScreen, 8, -60}.encode(&frame)
	if _, err := remote.Write(frame[:]); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case ok := <-result:
		if !ok {
			t.Fatal("布局未同步")
		}
	default:
		t.Fatal("未收到输入")
	}
}

func TestMultiPeerManualReturn(t *testing.T) {
	var gate controlGate
	stale := gate.generation.Load()
	if !gate.acquire(stale) || !gate.Load() || gate.acquire(stale) {
		t.Fatal("只能有一台对端持有控制权")
	}
	gate.release()
	if gate.Load() || gate.acquire(stale) {
		t.Fatal("返回后另一台对端不能复用旧的边缘命中")
	}
	if !gate.acquire(gate.generation.Load()) {
		t.Fatal("重新移动后应能再次跨屏")
	}
	gate.release()
	list := screens{{1, 0, 0, 1920, 1080, 100}, {2, -1280, 0, 1280, 720, 100}}
	for _, home := range []point{{0, 0}, {1919, 1079}, {-1280, 719}} {
		trip := crossing{home: home}
		dest := trip.manualHome(list)
		m, _ := list.at(home)
		if m.clip(dest) != dest {
			t.Fatal("F12 落点离开原屏")
		}
		for d := right; d <= top; d++ {
			if d.distance(dest.sub(m.origin()), m.size()) <= 6 {
				t.Fatalf("F12 落点仍会触发跨屏: %v", dest)
			}
		}
	}
}
