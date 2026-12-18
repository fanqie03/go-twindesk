//go:build windows || (darwin && !ios)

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
	var activeRoute *route
	var layout screens
	var placement event
	var changed <-chan struct{}
	if displays != nil {
		changed = displays.reconfigured
	}
	stale := func() bool {
		return activeRoute != nil && (displays.local.Load() != activeRoute.local || displays.remote.Load() != activeRoute.remote)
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
	var size point
	var entry edge
	var touchpad bool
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
			if touchpad && enabled {
				if list := enumerateScreens(); len(list) > 0 {
					layout = list
				}
			}
			continue
		case e = <-in:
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
			activeRoute = newRoute(local, remote, offset, whole)
			layout = *local
			dest := point{e.A, e.B}
			if _, ok := layout.at(dest); !ok || len(activeRoute.paths) == 0 {
				back(event{Kind: leave})
				continue
			}
			touchpad = false
			move(dest)
			enabled = true
		case enter:
			activeRoute = nil
			// 触控板没有物理屏幕边缘，保留当前光标并禁用越界返回。
			touchpad = e.B == padMode
			if touchpad {
				// 移动设备不协商 v4，独立刷新桌面接收端的可用显示器。
				if displays == nil && refresh == nil {
					ticker := time.NewTicker(time.Second)
					defer ticker.Stop()
					refresh = ticker.C
				}
				layout = enumerateScreens()
				if len(layout) == 0 {
					return errors.New("无法读取显示器")
				}
				enabled = true
				continue
			}
			if !edge(e.B).valid() {
				return errors.New("无效屏幕方向")
			}
			entry = edge(e.B).opposite()
			size = bounds()
			move(entry.position(e.A, 8, size))
			enabled = true
		case leave:
			release()
			enabled = false
		case motion:
			if !enabled {
				continue
			}
			p, ok := cursor()
			if !ok {
				return errors.New("无法读取鼠标位置")
			}
			// 先判断是否越过入口边，再裁剪坐标，避免拖动或沿边移动时误切回。
			nextPos := p.add(point{clamp(e.A, -65536, 65536), clamp(e.B, -65536, 65536)})
			if touchpad {
				if displays != nil {
					if local := displays.local.Load(); local != nil {
						layout = *local
					}
				}
				move(layout.constrain(p, nextPos))
				continue
			}
			if activeRoute != nil {
				if stale() {
					back(event{Kind: leave})
					continue
				}
				if len(held) == 0 {
					if home, ok := returnThrough(activeRoute.paths, p, nextPos); ok {
						back(event{leaveScreen, home.x, home.y})
						continue
					}
				}
				move(layout.constrain(p, nextPos))
				continue
			}
			distance := entry.distance(nextPos, size)
			if distance <= 0 && distance < entry.distance(p, size) && len(held) == 0 {
				back(event{leave, entry.ratio(nextPos, size), 0})
			} else {
				move(point{clamp(nextPos.x, 0, size.x), clamp(nextPos.y, 0, size.y)})
			}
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
