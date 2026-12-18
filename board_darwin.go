//go:build darwin && !ios

package main

import (
	"fmt"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Mac 实体主控为单连接。只在已取得双方布局后显示画布，触控板不占用排列区域。
func (p *panel) setupArrangement(link *session, d edge) {
	current := ui.NewSignal[*route](nil)
	link.onScreens = func() {
		mygo.RunOnMain(func() {
			if p.link != link {
				return
			}
			l := link.displays.Load()
			if l == nil || l.offline.Load() {
				current.Set(nil)
				return
			}
			r := l.restore(d, nil, true)
			l.route.Store(r)
			current.Set(r)
		})
	}
	p.arrangement = func() {
		ui.Show(func() bool { return current.Get() != nil }, func() {
			ui.Text("屏幕排列 · 拖动对端吸附，方向键微调")
			area := ui.Box().Style(s.Width(s.Fill), s.Height(210), s.Radius(8), s.Background(s.Palette.Surface))
			var view viewport
			var origin point
			var draft *route
			commit := func(r *route) {
				l := link.displays.Load()
				if l == nil || l.offline.Load() || r == nil || l.local.Load() != r.local || l.remote.Load() != r.remote {
					return
				}
				l.route.Store(r)
				current.Set(r)
				if l.save(r) != nil {
					p.status.Set("位置已生效，保存失败")
				}
			}
			ui.Watch(current.Get, func(next, prev *route) { draft = nil; area.Repaint() })
			area.Draw(func(painter *ui.Painter, box ui.Rect) {
				r := current.Get()
				if r == nil {
					return
				}
				if draft != nil {
					r = draft
				}
				shown := fit(append(r.appendTo(nil), *r.local...), int32(box.W), int32(box.H), 16)
				if draft == nil {
					view = shown
				}
				painter.Clip(box, 0, func() { paintMacLayout(painter, box, shown, r) })
			}).OnPointer(func(e ui.PointerEvent) {
				r := current.Get()
				if r == nil || view.scale == 0 {
					return
				}
				pos := point{int32(e.X), int32(e.Y)}
				switch e.Kind {
				case ui.PointerPress:
					world := view.delta(pos.sub(view.origin)).sub(r.offset)
					if _, ok := (*r.remote).at(world); ok {
						origin = pos
						draft = r
					}
				case ui.PointerMove, ui.PointerRelease:
					if draft == nil {
						return
					}
					draft = r.shifted(r.offset.add(view.delta(pos.sub(origin))), nil)
					if e.Kind == ui.PointerRelease {
						commit(draft)
						draft = nil
					}
				case ui.PointerCancel:
					draft = nil
				}
				area.Repaint()
			})
			for key, delta := range map[ui.Key]point{ui.KeyLeft: {-1, 0}, ui.KeyRight: {1, 0}, ui.KeyUp: {0, -1}, ui.KeyDown: {0, 1}} {
				ui.Shortcut(0, key, func() {
					if r := current.Get(); r != nil {
						commit(r.shifted(r.offset.add(delta), nil))
					}
				})
			}
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button(func() string {
					if r := current.Get(); r != nil && r.whole {
						return "整边缩放"
					}
					return "相接区段"
				}).OnClick(func() {
					if r := current.Get(); r != nil {
						commit(newRoute(r.local, r.remote, r.offset, !r.whole))
					}
				})
				ui.Button("重置位置").OnClick(func() {
					if r := current.Get(); r != nil {
						commit(r.shifted(centered(*r.local, *r.remote, d), nil))
					}
				})
			})
		})
	}
}

func paintMacLayout(p *ui.Painter, box ui.Rect, v viewport, r *route) {
	draw := func(list screens, offset point, name string, color s.Color) {
		for i, m := range list {
			a := v.project(m.origin().add(offset))
			b := v.project(m.origin().add(offset).add(point{m.W, m.H}))
			tile := ui.Rect{X: box.X + float32(a.x) + 2, Y: box.Y + float32(a.y) + 2, W: float32(b.x-a.x) - 4, H: float32(b.y-a.y) - 4}
			if tile.W <= 0 || tile.H <= 0 {
				continue
			}
			p.Fill(tile, color, 4)
			label := fmt.Sprintf("%s %d", name, i+1)
			if i == 0 {
				label += " ★"
			}
			if tile.W > 116 && tile.H > 52 {
				label += fmt.Sprintf("\n%d×%d · %d%%", m.W, m.H, m.Scale)
			}
			text := p.ShapeText(label, s.FontSize(13), 0)
			if text.Width <= tile.W && text.Height <= tile.H {
				p.Text(text, tile.X+(tile.W-text.Width)/2, tile.Y+(tile.H-text.Height)/2, s.Hex("#FFFFFF"))
			}
		}
	}
	draw(*r.local, point{}, "本机", s.Hex("#182B40"))
	draw(*r.remote, r.offset, "对端", s.Hex("#075969"))
	for _, path := range r.paths {
		a, b := v.segment(path)
		p.Line(box.X+float32(a.x), box.Y+float32(a.y), box.X+float32(b.x), box.Y+float32(b.y), 5, s.Hex("#4AE5B6"))
	}
}
