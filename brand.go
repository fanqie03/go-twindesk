package main

import (
	"image"
	"math"
)

// 品牌图形复刻站点资源 docs/assets/twindesk-mark.svg 的几何（128×128 视图）：
// 深墨绿圆角底板、白色描边的本机屏幕、薄荷绿描边的对端屏幕与跨屏箭头。
// 这里用同一条几何现场光栅化，避免为几个图标引入 SVG 解析库；站点 logo
// 一旦改动，必须同步修改本文件的常量与绘制顺序。
const (
	brandUnit    = 128.0
	brandRadius  = 30.0 // 底板圆角
	brandStroke  = 6.0  // 屏幕描边
	brandStrokeS = 5.0  // 支架与箭头描边
)

var (
	brandInk   = [3]uint8{0x11, 0x2b, 0x36} // #112b36
	brandPaper = [3]uint8{0xf2, 0xf6, 0xf3} // #f2f6f3
	brandMint  = [3]uint8{0x48, 0xd5, 0xb0} // #48d5b0
)

// 本机屏幕与支架、对端屏幕与箭头，坐标取自 SVG。
var (
	brandLocalScreen  = [4]float64{19, 25, 55, 43}
	brandRemoteScreen = [4]float64{69, 56, 42, 33}
	brandLocalLines   = [][4]float64{{37, 78, 56, 78}, {47, 68, 47, 78}, {28, 86, 67, 86}}
	brandRemoteLines  = [][4]float64{{81, 99, 100, 99}, {90, 89, 90, 99}, {77, 106, 105, 106}}
	brandArrowLines   = [][4]float64{{78, 39, 97, 39}, {90, 32, 97, 39}, {97, 39, 90, 46}}
)

type brandCanvas struct {
	img    *image.RGBA
	pixels float64 // 每个 SVG 单位对应的像素数
}

func brandImage(size int) *image.RGBA {
	if size < 8 {
		size = 8
	}
	c := &brandCanvas{img: image.NewRGBA(image.Rect(0, 0, size, size)), pixels: float64(size) / brandUnit}
	c.layer(brandInk, func(u, v float64) float64 {
		return fillCover(roundRectSDF(u, v, 0, 0, brandUnit, brandUnit, brandRadius), c.pixels)
	})
	c.layer(brandPaper, func(u, v float64) float64 {
		return strokeCover(roundRectSDF(u, v, brandLocalScreen[0], brandLocalScreen[1], brandLocalScreen[2], brandLocalScreen[3], 8), brandStroke, c.pixels)
	})
	c.lines(brandPaper, brandLocalLines, brandStroke)
	// 对端屏幕在 SVG 里是"墨绿填充 + 薄荷描边"：填充同时压掉本机屏幕穿过来的白线，
	// 因此这一层不能省。
	c.layer(brandInk, func(u, v float64) float64 {
		return fillCover(roundRectSDF(u, v, brandRemoteScreen[0], brandRemoteScreen[1], brandRemoteScreen[2], brandRemoteScreen[3], 7), c.pixels)
	})
	c.layer(brandMint, func(u, v float64) float64 {
		return strokeCover(roundRectSDF(u, v, brandRemoteScreen[0], brandRemoteScreen[1], brandRemoteScreen[2], brandRemoteScreen[3], 7), brandStroke, c.pixels)
	})
	c.lines(brandMint, brandRemoteLines, brandStrokeS)
	c.lines(brandMint, brandArrowLines, brandStrokeS)
	return c.img
}

// layer 按覆盖率把一层实心颜色叠加到画布上，输出预乘 alpha，供 AlphaBlend 直接使用。
func (c *brandCanvas) layer(col [3]uint8, cover func(u, v float64) float64) {
	b := c.img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if a := cover((float64(x)+0.5)/c.pixels, (float64(y)+0.5)/c.pixels); a > 0 {
				c.blend(x, y, col, math.Min(a, 1))
			}
		}
	}
}

func (c *brandCanvas) lines(col [3]uint8, lines [][4]float64, width float64) {
	c.layer(col, func(u, v float64) float64 {
		best := 0.0
		for _, l := range lines {
			d := math.Hypot(u-l[0], v-l[1])
			if dx, dy := l[2]-l[0], l[3]-l[1]; dx != 0 || dy != 0 {
				t := ((u-l[0])*dx + (v-l[1])*dy) / (dx*dx + dy*dy)
				t = math.Max(0, math.Min(1, t))
				d = math.Hypot(u-(l[0]+t*dx), v-(l[1]+t*dy))
			}
			best = math.Max(best, 0.5-(d-width/2)*c.pixels)
		}
		return math.Min(math.Max(best, 0), 1)
	})
}

func (c *brandCanvas) blend(x, y int, col [3]uint8, a float64) {
	off := c.img.PixOffset(x, y)
	dst := c.img.Pix[off : off+4]
	for i := 0; i < 3; i++ {
		dst[i] = uint8(float64(col[i])*a + float64(dst[i])*(1-a) + 0.5)
	}
	dst[3] = uint8(float64(dst[3])*(1-a) + 255*a + 0.5)
}

func fillCover(sdf, pixels float64) float64 { return clamp01(0.5 - sdf*pixels) }

func strokeCover(sdf, width, pixels float64) float64 {
	return clamp01(0.5 - (math.Abs(sdf)-width/2)*pixels)
}

func clamp01(v float64) float64 { return math.Min(math.Max(v, 0), 1) }

// roundRectSDF 返回圆角矩形的有符号距离：内部为负，边界为 0。
func roundRectSDF(u, v, x, y, w, h, r float64) float64 {
	qx := math.Abs(u-(x+w/2)) - (w/2 - r)
	qy := math.Abs(v-(y+h/2)) - (h/2 - r)
	outside := math.Hypot(math.Max(qx, 0), math.Max(qy, 0))
	inside := math.Min(math.Max(qx, qy), 0)
	return outside + inside - r
}
