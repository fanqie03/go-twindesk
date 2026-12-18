package main

import "math"

// 坐标与平台光标 API 一致，矩形左闭右开，主屏固定排在首位。
// Scale 仅供显示，Quartz 逻辑点和 Win32 物理像素都不重复缩放。
const maxScreens = 8

type monitor struct {
	ID                uint32
	X, Y, W, H, Scale int32
}
type screens []monitor

func (p point) add(q point) point { return point{p.x + q.x, p.y + q.y} }
func (p point) sub(q point) point { return point{p.x - q.x, p.y - q.y} }
func (p point) norm2() int64      { return int64(p.x)*int64(p.x) + int64(p.y)*int64(p.y) }
func clamp(n, lo, hi int32) int32 { return max(lo, min(hi, n)) }
func (m monitor) shift(p point) monitor {
	m.X += p.x
	m.Y += p.y
	return m
}
func (m monitor) origin() point { return point{m.X, m.Y} }
func (m monitor) size() point   { return point{m.W - 1, m.H - 1} }
func (m monitor) center() point { return point{m.X + m.W/2, m.Y + m.H/2} }
func (m monitor) clip(p point) point {
	return point{clamp(p.x, m.X, m.X+m.W-1), clamp(p.y, m.Y, m.Y+m.H-1)}
}

func (m monitor) overlaps(n monitor) bool {
	return m.X < n.X+n.W && n.X < m.X+m.W && m.Y < n.Y+n.H && n.Y < m.Y+m.H
}

func (s screens) extent() monitor {
	r := s[0]
	for _, m := range s[1:] {
		x, y := min(m.X, r.X), min(m.Y, r.Y)
		r.W = max(r.X+r.W, m.X+m.W) - x
		r.H = max(r.Y+r.H, m.Y+m.H) - y
		r.X, r.Y = x, y
	}
	return r
}

func (s screens) at(p point) (monitor, bool) {
	for _, m := range s {
		if m.clip(p) == p {
			return m, true
		}
	}
	return monitor{}, false
}

// 允许穿过本机接缝，落在空洞则沿原屏边滑动，避免系统任意吸附。
func (s screens) constrain(p, next point) point {
	if _, ok := s.at(next); ok {
		return next
	}
	if m, ok := s.at(p); ok {
		return m.clip(next)
	}
	return s[0].clip(next)
}

func (d edge) axes(p point) (normal, along int32) {
	if d == top || d == bottom {
		return p.y, p.x
	}
	return p.x, p.y
}

func (d edge) xy(normal, along int32) point {
	x, y := d.axes(point{normal, along})
	return point{x, y}
}
func (d edge) side(m monitor) (line, start, end int32) {
	line, start = d.axes(m.origin())
	width, height := d.axes(point{m.W, m.H})
	if d == right || d == bottom {
		line += width
	}
	return line, start, start + height
}

func (d edge) inset(m monitor, along, depth int32) point {
	line, _, _ := d.side(m)
	width, _ := d.axes(point{m.W, m.H})
	depth = min(depth, width/2)
	if d == right || d == bottom {
		line -= depth + 1
	} else {
		line += depth
	}
	return d.xy(line, along)
}

func centered(a, b screens, d edge) point {
	line, start, end := d.side(a.extent())
	other, low, high := d.opposite().side(b.extent())
	return d.xy(line-other, (start+end-low-high)/2)
}

func blocked(a, b screens, offset point) bool {
	for _, m := range a {
		for _, n := range b {
			if m.overlaps(n.shift(offset)) {
				return true
			}
		}
	}
	return false
}

// 设备整体平移，枚举能贴住本机的边。沿边方向尝试障碍物两端，
// 允许多台设备分占同一条边，但不会将另一台被控机当作中继。
func snap(a, b, occupied screens, want point) (point, bool) {
	best := int64(math.MaxInt64)
	var result point
	for _, src := range a {
		for _, dst := range b {
			for d := right; d <= top; d++ {
				line, start, end := d.side(src)
				other, lo, hi := d.opposite().side(dst)
				normal := line - other
				_, along := d.axes(want)
				margin := min(int32(32), end-start, hi-lo)
				low, high := start-hi+margin, end-lo-margin
				try := func(offset int32) {
					if offset < low || offset > high {
						return
					}
					pos := d.xy(normal, offset)
					cost := pos.sub(want).norm2()
					if cost >= best {
						return
					}
					if blocked(a, b, pos) || blocked(occupied, b, pos) {
						return
					}
					best, result = cost, pos
				}
				try(clamp(along, low, high))
				if best == 0 {
					return result, true
				}
				for _, obstacles := range []screens{a, occupied} {
					for _, ob := range obstacles {
						x, y := d.axes(ob.origin())
						w, h := d.axes(point{ob.W, ob.H})
						for _, m := range b {
							u, v := d.axes(m.origin())
							mw, mh := d.axes(point{m.W, m.H})
							if u+normal < x+w && u+normal+mw > x {
								try(y - v - mh)
								try(y + h - v)
							}
						}
					}
				}
			}
		}
	}
	return result, best != math.MaxInt64
}

type passage struct {
	from, to                           monitor
	side                               edge
	start, end, targetStart, targetEnd int32
}

// 非重叠的两组矩形只有在外轮廓才可能相接。两端分别使用本机坐标。
func passages(a, b screens, offset point, whole bool) []passage {
	var paths []passage
	for _, src := range a {
		for _, dst := range b {
			for d := right; d <= top; d++ {
				line, lo, hi := d.side(src)
				other, begin, end := d.opposite().side(dst.shift(offset))
				start, stop := max(lo, begin), min(hi, end)
				if line != other || start >= stop {
					continue
				}
				_, delta := d.axes(offset)
				paths = append(paths, passage{src, dst, d, start, stop, start - delta, stop - delta})
			}
		}
	}
	// 一条边有多个邻居时保留精确区段，防止整边缩放抢占接缝或另一出口。
	if whole {
		for i, p := range paths {
			if isolated(a, p.from, p.side, paths, false) && isolated(b, p.to, p.side.opposite(), paths, true) {
				_, paths[i].start, paths[i].end = p.side.side(p.from)
				_, paths[i].targetStart, paths[i].targetEnd = p.side.opposite().side(p.to)
			}
		}
	}
	return paths
}

func isolated(group screens, m monitor, d edge, paths []passage, target bool) bool {
	line, lo, hi := d.side(m)
	for _, n := range group {
		other, start, end := d.opposite().side(n)
		if other == line && lo < end && start < hi {
			return false
		}
	}
	count := 0
	for _, p := range paths {
		if (!target && p.from == m && p.side == d) || (target && p.to == m && p.side.opposite() == d) {
			count++
		}
	}
	return count == 1
}

func (p passage) distance(pos point) int32 {
	return p.side.distance(pos.sub(p.from.origin()), p.from.size())
}

func (p passage) landing(along, depth int32) point {
	span := int64(max(1, p.end-p.start-1))
	mapped := int32((int64(along-p.start)*int64(p.targetEnd-p.targetStart-1) + span/2) / span)
	return p.side.opposite().inset(p.to, p.targetStart+mapped, depth)
}

// 被控端可能一帧越过边界多个像素，按运动轨迹与边的交点判断，避免沿边误返。
func returnThrough(paths []passage, pos, next point) (point, bool) {
	for _, p := range paths {
		if p.from.clip(pos) != pos {
			continue
		}
		before, after := p.distance(pos), p.distance(next)
		if after > 0 || after >= before {
			continue
		}
		_, a := p.side.axes(pos)
		_, b := p.side.axes(next)
		along := a + int32(int64(b-a)*int64(before)/int64(before-after))
		if along >= p.start && along < p.end {
			return p.landing(along, 24), true
		}
	}
	return point{}, false
}
