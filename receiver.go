//go:build windows || (darwin && !ios)

package main

import (
	"context"
	"errors"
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
	var size point
	var entry edge
	var touchpad bool
	for {
		var e event
		select {
		case <-ctx.Done():
			return nil
		case e = <-in:
		}
		switch e.Kind {
		case enter:
			// 触控板没有物理屏幕边缘，保留当前光标并禁用越界返回。
			touchpad = e.B == padMode
			if touchpad {
				size = bounds()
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
			nextPos := point{p.x + e.A, p.y + e.B}
			distance := entry.distance(nextPos, size)
			if !touchpad && distance <= 0 && distance < entry.distance(p, size) && len(held) == 0 {
				enabled = false
				select {
				case out <- event{leave, entry.ratio(nextPos, size), 0}:
				case <-ctx.Done():
					return nil
				}
			} else {
				move(point{min(size.x, max(0, nextPos.x)), min(size.y, max(0, nextPos.y))})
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
