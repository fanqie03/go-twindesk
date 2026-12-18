//go:build windows || (darwin && !ios)

package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
)

// 仅按已认证的公钥指纹保存设备偏移。保留原 layout 文件供方向选择和旧协议读取。
type placementConfig struct {
	X, Y  int32
	Whole bool
}

func (l *displayLink) configPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "screens", l.identity+".json"), nil
}

func (l *displayLink) save(r *route) error {
	path, err := l.configPath()
	if err != nil {
		return err
	}
	data, err := json.Marshal(placementConfig{r.offset.x, r.offset.y, r.whole})
	if err != nil {
		return err
	}
	return writeLayout(path, data)
}

func (l *displayLink) restore(d edge, occupied screens, allowWhole bool) *route {
	a, b := l.local.Load(), l.remote.Load()
	if a == nil || b == nil {
		return nil
	}
	want := centered(*a, *b, d)
	whole := false
	if path, err := l.configPath(); err == nil {
		var cfg placementConfig
		data, err := os.ReadFile(path)
		if err == nil && json.Unmarshal(data, &cfg) == nil && cfg.X >= -1<<22 && cfg.X <= 1<<22 && cfg.Y >= -1<<22 && cfg.Y <= 1<<22 {
			want = point{cfg.X, cfg.Y}
			whole = cfg.Whole && allowWhole
		}
	}
	offset, ok := snap(*a, *b, occupied, want)
	if !ok {
		return nil
	}
	return newRoute(a, b, offset, whole)
}

func (r *route) shifted(want point, occupied screens) *route {
	offset, ok := snap(*r.local, *r.remote, occupied, want)
	if !ok || offset == r.offset {
		return r
	}
	return newRoute(r.local, r.remote, offset, r.whole)
}

func (r *route) appendTo(list screens) screens {
	for _, m := range *r.remote {
		list = append(list, m.shift(r.offset))
	}
	return list
}

// 拖动期间固定视口，松手后才重新居中，避免指针下的显示器随缩放漂移。
type viewport struct {
	scale  float64
	origin point
}

func fit(list screens, width, height, pad int32) viewport {
	box := list.extent()
	scale := min(float64(max(1, width-pad*2))/float64(box.W), float64(max(1, height-pad*2))/float64(box.H))
	v := viewport{scale: scale}
	v.origin = point{width / 2, height / 2}.sub(v.project(box.center()))
	return v
}

func (v viewport) project(p point) point {
	return v.origin.add(point{int32(math.Round(float64(p.x) * v.scale)), int32(math.Round(float64(p.y) * v.scale))})
}

func (v viewport) delta(p point) point {
	return point{int32(math.Round(float64(p.x) / v.scale)), int32(math.Round(float64(p.y) / v.scale))}
}

func (v viewport) segment(p passage) (point, point) {
	line, _, _ := p.side.side(p.from)
	return v.project(p.side.xy(line, p.start)), v.project(p.side.xy(line, p.end))
}
