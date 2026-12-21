//go:build windows

package main

// 旧协议只支持主屏和比例坐标，仍须避开主屏与本机扩展屏之间的接缝。
type crossing struct {
	home      point
	entry     event
	placement event
	side      edge
}

func (l *displayLink) crossingAt(pos point, d edge, armed *bool) (crossing, bool) {
	if l == nil {
		size := bounds()
		if pos.x < 0 || pos.x > size.x || pos.y < 0 || pos.y > size.y {
			return crossing{}, false
		}
		dist := d.distance(pos, size)
		if dist > 6 {
			*armed = true
		}
		if !*armed || dist != 0 {
			return crossing{}, false
		}
		line, _, _ := d.side(monitor{W: size.x + 1, H: size.y + 1})
		if d == left || d == top {
			line--
		}
		_, along := d.axes(pos)
		if _, ok := enumerateScreens().at(d.xy(line, along)); ok {
			return crossing{}, false
		}
		ratio := d.ratio(pos, size)
		return crossing{home: pos, entry: event{enter, ratio, int32(d)}, side: d}, true
	}
	r := l.route.Load()
	if r == nil || r.local != l.local.Load() || r.remote != l.remote.Load() {
		return crossing{}, false
	}
	near := false
	for _, p := range r.paths {
		if p.from.clip(pos) != pos {
			continue
		}
		_, along := p.side.axes(pos)
		if along < p.start || along >= p.end {
			continue
		}
		dist := p.distance(pos)
		if dist <= 6 {
			near = true
		}
		if dist == 0 && *armed {
			dest := p.landing(along, 8)
			kind := int32(placeScreens)
			if r.whole {
				kind = placeWhole
			}
			return crossing{
				home: pos, side: p.side,
				entry:     event{enterScreen, dest.x, dest.y},
				placement: event{kind, r.offset.x, r.offset.y},
			}, true
		}
	}
	if !near {
		*armed = true
	}
	return crossing{}, false
}

func (c crossing) returned(e event) point {
	if c.entry.Kind == enterScreen {
		dest := point{e.A, e.B}
		if e.Kind == leaveScreen {
			return dest
		}
		return c.home
	}
	return c.side.position(e.A, 24, bounds())
}

// 断线或热插拔时原来的屏幕可能已消失，回退到当前主屏中央。
func (c crossing) safeHome() point {
	list := enumerateScreens()
	if _, ok := list.at(c.home); !ok && len(list) > 0 {
		return list[0].center()
	}
	return c.home
}

// F12 是主动收回，停在原屏内部，避免角落处另一个方向也命中切换边。
func (c crossing) manualHome(list screens) point {
	m, ok := list.at(c.home)
	if !ok {
		return c.home
	}
	dx, dy := min(int32(24), (m.W-1)/2), min(int32(24), (m.H-1)/2)
	return point{clamp(c.home.x, m.X+dx, m.X+m.W-1-dx), clamp(c.home.y, m.Y+dy, m.Y+m.H-1-dy)}
}
