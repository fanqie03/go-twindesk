package main

import (
	"image"
	"image/color"
)

// 品牌图形：圆角蓝底 + 两块并排的屏幕。托盘图标、Windows 面板与 Android 头部
// 都按同一份 32×32 网格绘制，改形状时三处要一起改，避免三种 logo 各不相同。
// 这里只生成带透明边角的位图，供 Android 的 ui.Image 与托盘 PNG 直接使用。
const (
	brandGrid    = 32.0
	brandBlueR   = 28
	brandBlueG   = 99
	brandBlueB   = 220
	brandWhiteR  = 244
	brandWhiteG  = 249
	brandWhiteB  = 255
	brandRadius  = 5.0 // 圆角半径，同样以 32 网格为单位
	brandInset   = 2.0 // 内屏相对外框的内缩
	brandScreenY = 8.0
	brandScreenH = 12.0
	brandScreenW = 12.0
	brandStandH  = 4.0
)

func brandImage(size int) *image.RGBA {
	if size < 8 {
		size = 8
	}
	unit := float64(size) / brandGrid
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	// 背景：圆角方块。四角留透，贴到任何底色上都不会出现方框。
	blue := rgba(brandBlueR, brandBlueG, brandBlueB)
	white := rgba(brandWhiteR, brandWhiteG, brandWhiteB)
	brandFillRound(img, 0, 0, float64(size), float64(size), brandRadius*unit, blue)
	for _, x := range []float64{2, 18} {
		brandFillRound(img, x*unit, brandScreenY*unit, brandScreenW*unit, brandScreenH*unit, 1.5*unit, white)
		// 内屏用底色再画一次，形成白色屏幕边框。
		brandFill(img, (x+brandInset)*unit, (brandScreenY+brandInset)*unit, (brandScreenW-2*brandInset)*unit, (brandScreenH-2*brandInset)*unit, blue)
		// 底座让图形看起来像显示器而不是色块。
		brandFill(img, (x+4)*unit, (brandScreenY+brandScreenH)*unit, 4*unit, brandStandH*unit, white)
	}
	return img
}

func rgba(r, g, b uint8) (c [4]uint8) { return [4]uint8{r, g, b, 255} }

func colorRGBA(c [4]uint8) color.RGBA { return color.RGBA{R: c[0], G: c[1], B: c[2], A: c[3]} }

func brandFill(img *image.RGBA, x, y, w, h float64, c [4]uint8) {
	bounds := img.Bounds()
	for py := int(y + 0.5); py < int(y+h+0.5); py++ {
		if py < bounds.Min.Y || py >= bounds.Max.Y {
			continue
		}
		for px := int(x + 0.5); px < int(x+w+0.5); px++ {
			if px < bounds.Min.X || px >= bounds.Max.X {
				continue
			}
			img.SetRGBA(px, py, colorRGBA(c))
		}
	}
}

// 圆角矩形按像素中心的距离判定，小尺寸图标不需要更精细的抗锯齿。
func brandFillRound(img *image.RGBA, x, y, w, h, radius float64, c [4]uint8) {
	bounds := img.Bounds()
	right, bottom := x+w, y+h
	for py := int(y); py < int(bottom+0.5); py++ {
		if py < bounds.Min.Y || py >= bounds.Max.Y {
			continue
		}
		for px := int(x); px < int(right+0.5); px++ {
			if px < bounds.Min.X || px >= bounds.Max.X {
				continue
			}
			cx, cy := float64(px)+0.5, float64(py)+0.5
			dx, dy := 0.0, 0.0
			if cx < x+radius {
				dx = x + radius - cx
			} else if cx > right-radius {
				dx = cx - (right - radius)
			}
			if cy < y+radius {
				dy = y + radius - cy
			} else if cy > bottom-radius {
				dy = cy - (bottom - radius)
			}
			if dx*dx+dy*dy <= radius*radius {
				img.SetRGBA(px, py, colorRGBA(c))
			}
		}
	}
}
