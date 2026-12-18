//go:build darwin && !ios

package main

import (
	"context"
	"errors"
	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"net"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// 从 Finder 启动时 PATH 可能不含 Homebrew 安装目录。
func githubCommand(ctx context.Context, args ...string) *exec.Cmd {
	for _, path := range []string{"gh", "/opt/homebrew/bin/gh", "/usr/local/bin/gh"} {
		if exe, err := exec.LookPath(path); err == nil {
			return exec.CommandContext(ctx, exe, args...)
		}
	}
	return exec.CommandContext(ctx, "gh", args...)
}

// 事件源只在跨屏期间启用，所有回调在同一个已锁定的 CFRunLoop 线程运行。
var quartz struct {
	buttonDown     func(int32, uint32) bool
	keyDown        func(int32, uint16) bool
	createTap      func(uint32, uint32, uint32, uint64, uintptr, uintptr) uintptr
	enableTap      func(uintptr, bool)
	source         func(uintptr, uintptr, int64) uintptr
	loop           func() uintptr
	add            func(uintptr, uintptr, uintptr)
	remove         func(uintptr, uintptr, uintptr)
	run            func(uintptr, float64, bool) int32
	field          func(uintptr, uint32) int64
	warp           func(cgPoint) int32
	mode, callback uintptr
}

type macCapture struct {
	out               chan<- event
	returning, failed bool
	mods              map[int32]bool
}

var captureMac *macCapture

func loadTap(lib uintptr) {
	var makeString func(uintptr, string, uint32) uintptr
	for symbol, fn := range map[string]any{
		"CGEventSourceButtonState": &quartz.buttonDown, "CGEventSourceKeyState": &quartz.keyDown,
		"CGEventTapCreate": &quartz.createTap, "CGEventTapEnable": &quartz.enableTap,
		"CFMachPortCreateRunLoopSource": &quartz.source, "CFRunLoopGetCurrent": &quartz.loop,
		"CFRunLoopAddSource": &quartz.add, "CFRunLoopRemoveSource": &quartz.remove,
		"CFRunLoopRunInMode": &quartz.run, "CGEventGetIntegerValueField": &quartz.field,
		"CGWarpMouseCursorPosition": &quartz.warp, "CFStringCreateWithCString": &makeString,
	} {
		purego.RegisterLibFunc(fn, lib, symbol)
	}
	quartz.mode = makeString(0, "kCFRunLoopDefaultMode", 0x08000100)
	quartz.callback = purego.NewCallback(macCallback)
}
func macCallback(proxy uintptr, kind uint32, ev, ref uintptr) uintptr {
	c := captureMac
	if c == nil {
		return ev
	}
	if kind >= 0xfffffffe {
		c.returning = true
		return ev
	}
	if c.returning {
		return ev
	}
	var e event
	switch kind {
	case 5, 6, 7, 27:
		e = event{motion, int32(quartz.field(ev, 4)), int32(quartz.field(ev, 5))}
	case 1, 2, 3, 4:
		e = event{button, 1 << kind, 0}
	case 25, 26:
		e = event{button, 32 << (kind - 25), 0}
	case 22:
		delta := int32(quartz.field(ev, 11))
		e = event{button, 2048, delta * 120}
		if delta == 0 {
			e = event{button, 4096, -int32(quartz.field(ev, 12)) * 120}
		}
	case 10, 11, 12:
		code := uint16(quartz.field(ev, 9))
		if code == 111 {
			c.returning = true
			return 0
		}
		var vk int32
		for k, v := range macKeys {
			if v == code {
				vk = k
				break
			}
		}
		if vk == 0 {
			return 0
		}
		e = event{key, vk, 0}
		if kind == 12 {
			c.mods[vk] = !c.mods[vk]
		}
		if kind == 11 || (kind == 12 && !c.mods[vk]) {
			e.B = 2
		}
		if vk == 163 || vk == 165 || (vk >= 33 && vk <= 46) {
			e.B |= 1
		}
	default:
		return ev
	}
	select {
	case c.out <- e:
	default:
		c.failed = true
		c.returning = true
	}
	return 0
}

// 只在命中出口时查询组合会话状态，避免拖拽和快捷键跨设备拆开。
func macIdle() bool {
	for button := uint32(0); button < 5; button++ {
		if quartz.buttonDown(0, button) {
			return false
		}
	}
	for _, key := range macKeys {
		if quartz.keyDown(0, key) {
			return false
		}
	}
	return true
}
func macControl(ctx context.Context, d edge, in <-chan event, out chan<- event) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var mask uint64
	for _, i := range []uint{1, 2, 3, 4, 5, 6, 7, 10, 11, 12, 22, 25, 26, 27} {
		mask |= 1 << i
	}
	tap := quartz.createTap(1, 0, 0, mask, quartz.callback, 0)
	if tap == 0 {
		return errors.New("请允许输入监控和辅助功能")
	}
	defer releaseEvent(tap)
	quartz.enableTap(tap, false)
	source := quartz.source(0, tap, 0)
	if source == 0 {
		return errors.New("创建事件源失败")
	}
	defer releaseEvent(source)
	loop := quartz.loop()
	quartz.add(loop, source, quartz.mode)
	defer quartz.remove(loop, source, quartz.mode)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	armed := false
	displays := displayContext(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		p, ok := cursor()
		if !ok {
			continue
		}
		trip, hit := displays.crossingAt(p, d, &armed)
		if !hit || !macIdle() {
			continue
		}
		armed = false
		if trip.entry.Kind == enterScreen {
			select {
			case out <- trip.placement:
			case <-ctx.Done():
				return nil
			}
		}
		select {
		case out <- trip.entry:
		case <-ctx.Done():
			return nil
		}
		cap := &macCapture{out: out, mods: map[int32]bool{}}
		captureMac = cap
		quartz.enableTap(tap, true)
		for !cap.returning && ctx.Err() == nil {
			quartz.run(quartz.mode, 0.012, true)
			select {
			case e := <-in:
				if e.Kind == leave || e.Kind == leaveScreen {
					trip.home = trip.returned(e)
					cap.returning = true
				}
			default:
			}
		}
		quartz.enableTap(tap, false)
		captureMac = nil
		home := trip.safeHome()
		quartz.warp(cgPoint{float64(home.x), float64(home.y)})
		if cap.failed {
			return errors.New("输入队列已满")
		}
		select {
		case out <- event{Kind: leave}:
		case <-ctx.Done():
			return nil
		}
	}
}
func physicalControls(p *panel) {
	chosen := ui.NewSignal(right)
	ui.Button(func() string { return "对端位置 · " + edgeNames[chosen.Get()] + "  ↻" }).OnClick(func() { chosen.Set((chosen.Get() + 1) % 4) })
	ui.PrimaryButton("使用实体键鼠跨屏").OnClick(func() {
		addr := strings.TrimSpace(p.host.Get())
		if net.ParseIP(addr).To4() == nil {
			p.status.Set("请输入电脑 IPv4")
			return
		}
		if trusted == nil {
			if err := initQuartz(); err != nil {
				p.status.Set(err.Error())
				return
			}
		}
		if !trusted() {
			p.status.Set("请允许辅助功能与输入监控")
			return
		}
		d := chosen.Get()
		p.startConfigured(addr, func(ctx context.Context, in <-chan event, out chan<- event) error { return macControl(ctx, d, in, out) }, func(link *session) { p.setupArrangement(link, d) })
	})
	login := ui.NewSignal(mygo.App.OpenAtLogin())
	ui.Button(func() string {
		if login.Get() {
			return "关闭登录自启动"
		}
		return "开启登录自启动"
	}).OnClick(func() {
		enabled := !mygo.App.OpenAtLogin()
		if err := mygo.App.SetOpenAtLogin(enabled); err != nil {
			p.status.Set(err.Error())
			return
		}
		login.Set(enabled)
		if enabled {
			p.status.Set("已开启登录自启动")
		} else {
			p.status.Set("已关闭登录自启动")
		}
	})
}
