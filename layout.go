package main

import (
	"os"
	"path/filepath"
	"slices"
)

// 方向以主控机为参照。旧版 enter 事件的 B 为 0，仍对应右侧。
type edge int32

type point struct{ x, y int32 }

func proportional(y, height int32) int32 {
	return int32(int64(min(height, max(0, y))) * 65535 / int64(height))
}

func fromRatio(r, height int32) int32 {
	return int32(int64(min(65535, max(0, r))) * int64(height) / 65535)
}

const (
	right edge = iota
	left
	bottom
	top
)

var edgeNames = []string{"右侧", "左侧", "下方", "上方"}

func (d edge) valid() bool { return d >= right && d <= top }

// 将四种方向统一为两个坐标：距切换边的距离、沿边方向的位置。
// 对端从相反边进入，沿边位置按分辨率等比例映射。
func (d edge) distance(p, size point) int32 {
	switch d {
	case left:
		return p.x
	case top:
		return p.y
	case bottom:
		return size.y - p.y
	default:
		return size.x - p.x
	}
}
func (d edge) ratio(p, size point) int32 {
	if d == top || d == bottom {
		return proportional(p.x, size.x)
	}
	return proportional(p.y, size.y)
}
func (d edge) position(ratio, inset int32, size point) point {
	switch d {
	case left:
		return point{inset, fromRatio(ratio, size.y)}
	case top:
		return point{fromRatio(ratio, size.x), inset}
	case bottom:
		return point{fromRatio(ratio, size.x), size.y - inset}
	default:
		return point{size.x - inset, fromRatio(ratio, size.y)}
	}
}

// 枚举按右左、下上成对排列，翻转最低位即为相对边。
func (d edge) opposite() edge { return d ^ 1 }

// 只保存方向。临时文件和目标文件在同一目录，避免写入中断留下半份配置。
func layoutPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "GoTwinDesk", "layout"), nil
}
func loadLayout() edge {
	path, err := layoutPath()
	if err != nil {
		return right
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return right
	}
	d := edge(slices.Index(edgeNames, string(data)))
	if !d.valid() {
		return right
	}
	return d
}
func saveLayout(d edge) error {
	path, err := layoutPath()
	if err != nil {
		return err
	}
	return writeLayout(path, []byte(edgeNames[d]))
}
func writeLayout(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "layout-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
