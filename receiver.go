//go:build windows

package main

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"
)

func releaseFor(e event) (event, bool) {
	if e.Kind == key {
		e.B |= 2
		return e, true
	}
	switch e.A {
	case 2, 8, 32, 128:
		e.A *= 2
	case 4, 16, 64, 256:
	// 已是释放事件，重复处理仍返回相同结果。
	default:
		return event{}, false
	}
	return e, true
}

func receive(ctx context.Context, in <-chan event, out chan<- event) error {
	defer physicalCoordinates()()
	displays := displayContext(ctx)
	var target pointerTarget
	var placement event
	var changed <-chan struct{}
	if displays != nil {
		changed = displays.reconfigured
	}
	stale := func() bool {
		return target.activeRoute != nil && (displays.local.Load() != target.activeRoute.local || displays.remote.Load() != target.activeRoute.remote)
	}
	var refresh <-chan time.Time
	// 只记录本次远程输入按下的键，切回、断线及报错共用一条清理路径。
	held := map[event]bool{}
	release := func() {
		for e := range held {
			inject(e)
			delete(held, e)
		}
	}
	defer release()
	enabled := false
	back := func(e event) {
		enabled = false
		release()
		select {
		case out <- e:
		case <-ctx.Done():
		}
	}
	for {
		var e event
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
			// 显示器拔出时，即使用户只按着键盘也要立即释放输入。
			if enabled && stale() {
				back(event{Kind: leave})
			}
			continue
		case <-refresh:
			if target.touchpad && enabled {
				if list := enumerateScreens(); len(list) > 0 {
					target.layout = list
				}
			}
			continue
		case e = <-in:
		}
		if e.Kind == motion {
			if !enabled {
				continue
			}
			if stale() {
				back(event{Kind: leave})
				continue
			}
			if target.touchpad && displays != nil {
				if local := displays.local.Load(); local != nil {
					target.layout = *local
				}
			}
			pos, ok := cursor()
			if !ok {
				return errors.New("无法读取鼠标位置")
			}
			next, returned := target.moveBatch(pos, e, in, len(held) != 0, move)
			if returned.Kind != 0 {
				back(returned)
				continue
			}
			if next.Kind == 0 {
				continue
			}
			// 批内读到的按键或控制帧在当前位置立即处理，不能越过它继续取位移。
			e = next
		}
		switch e.Kind {
		case placeScreens, placeWhole:
			if displays == nil || enabled || e.A < -1<<22 || e.A > 1<<22 || e.B < -1<<22 || e.B > 1<<22 {
				return errors.New("无效屏幕偏移")
			}
			placement = e
		case enterScreen:
			if displays == nil || placement.Kind == 0 || enabled {
				return errors.New("缺少屏幕排列")
			}
			// 反向通道使用相反偏移，整个往返固定同一份布局。热插拔时交还主控。
			local, remote := displays.local.Load(), displays.remote.Load()
			offset := point{-placement.A, -placement.B}
			whole := placement.Kind == placeWhole
			placement = event{}
			if local == nil || remote == nil || blocked(*local, *remote, offset) {
				back(event{Kind: leave})
				continue
			}
			target.activeRoute = newRoute(local, remote, offset, whole)
			target.layout = *local
			dest := point{e.A, e.B}
			if _, ok := target.layout.at(dest); !ok || len(target.activeRoute.paths) == 0 {
				back(event{Kind: leave})
				continue
			}
			target.touchpad = false
			move(dest)
			enabled = true
		case enter:
			target.activeRoute = nil
			// 触控板没有物理屏幕边缘，保留当前光标并禁用越界返回。
			target.touchpad = e.B == padMode
			if target.touchpad {
				// 移动设备不协商 v4，独立刷新桌面接收端的可用显示器。
				if displays == nil && refresh == nil {
					ticker := time.NewTicker(time.Second)
					defer ticker.Stop()
					refresh = ticker.C
				}
				target.layout = enumerateScreens()
				if len(target.layout) == 0 {
					return errors.New("无法读取显示器")
				}
				enabled = true
				continue
			}
			if !edge(e.B).valid() {
				return errors.New("无效屏幕方向")
			}
			target.entry = edge(e.B).opposite()
			target.size = bounds()
			move(target.entry.position(e.A, 8, target.size))
			enabled = true
		case leave:
			release()
			enabled = false
		case character:
			if !enabled || !utf8.ValidRune(e.A) || !typeRune(e.A) {
				return errors.New("文本输入失败")
			}
		case button, key:
			if !enabled {
				continue
			}
			up, paired := releaseFor(e)
			if e.Kind == key && (e.A < 1 || e.A > 254 || e.B & ^int32(3) != 0) {
				return errors.New("无效按键")
			}
			if e.Kind == button && paired {
				if e.A == 128 || e.A == 256 {
					if e.B != 1 && e.B != 2 {
						return errors.New("无效侧键")
					}
				} else if e.B != 0 {
					return errors.New("无效鼠标数据")
				}
			}
			if e.Kind == button && !paired && e.A != 2048 && e.A != 4096 {
				return errors.New("无效鼠标事件")
			}
			if !inject(e) {
				return errors.New("无法发送输入")
			}
			if paired {
				if e == up {
					delete(held, up)
				} else {
					held[up] = true
				}
			}
		default:
			return errors.New("无效事件")
		}
	}
}

type pointerTarget struct {
	activeRoute *route
	layout      screens
	size        point
	entry       edge
	touchpad    bool
}

// 只消费已经积压的位移，不等下一帧。逐段裁剪并检测越界，避免直接相加吞掉折返。
// 遇到转向先提交拐点，保留拖动手势；限制批量以便及时响应取消和热插拔。
func (t *pointerTarget) moveBatch(pos point, e event, in <-chan event, held bool, set func(point)) (next, returned event) {
	start := pos
	remaining := min(len(in), 15)
	for {
		dest := pos.add(point{clamp(e.A, -65536, 65536), clamp(e.B, -65536, 65536)})
		if t.activeRoute != nil && !held {
			if home, ok := returnThrough(t.activeRoute.paths, pos, dest); ok {
				returned = event{leaveScreen, home.x, home.y}
				break
			}
		}
		if t.touchpad || t.activeRoute != nil {
			pos = t.layout.constrain(pos, dest)
		} else {
			distance := t.entry.distance(dest, t.size)
			if !held && distance <= 0 && distance < t.entry.distance(pos, t.size) {
				returned = event{leave, t.entry.ratio(dest, t.size), 0}
				break
			}
			pos = point{clamp(dest.x, 0, t.size.x), clamp(dest.y, 0, t.size.y)}
		}
		if remaining == 0 {
			break
		}
		remaining--
		e = <-in
		if e.Kind != motion {
			next = e
			break
		}
		delta := pos.sub(start)
		if int64(delta.x)*int64(e.A) < 0 || int64(delta.y)*int64(e.B) < 0 {
			set(pos)
			start = pos
		}
	}
	if pos != start {
		set(pos)
	}
	return next, returned
}
