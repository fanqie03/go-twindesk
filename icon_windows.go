//go:build windows

package main

import (
	"image"
	"unsafe"
)

type bitmapInfoHeader struct {
	size          uint32
	width, height int32
	planes, bits  uint16
	compression   uint32
	sizeImage     uint32
	xPels, yPels  int32
	clrUsed       uint32
	clrImportant  uint32
}

// brandDIB 把品牌图形写成顶向下的 32 位 BGRA DIB 段（保留预乘 alpha），
// 面板绘制与窗口图标共用；调用方负责 DeleteObject 释放位图。
func brandDIB(mark *image.RGBA) uintptr {
	size := mark.Bounds().Dx()
	bmi := bitmapInfoHeader{size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), width: int32(size), height: -int32(size), planes: 1, bits: 32}
	var bits unsafe.Pointer
	bitmap, _, _ := gdi.NewProc("CreateDIBSection").Call(0, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == nil {
		return 0
	}
	px := unsafe.Slice((*byte)(bits), size*size*4)
	for i := 0; i < size*size; i++ {
		px[i*4], px[i*4+1], px[i*4+2], px[i*4+3] = mark.Pix[i*4+2], mark.Pix[i*4+1], mark.Pix[i*4], mark.Pix[i*4+3]
	}
	return bitmap
}

// 标题栏和任务栏图标用同一份品牌图形生成，避免面板有 logo、任务栏还是默认图标。
// Windows 图标需要色彩位图加一张单色掩码（1 表示透明），掩码按 alpha 是否为零生成，
// 图标的边缘由色彩位图自身的 alpha 继续做平滑。
func applyWindowIcon(hwnd uintptr) {
	const n = 32
	mark := brandImage(n)
	color := brandDIB(mark)
	if color == 0 {
		return
	}
	mask := make([]byte, n*4)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if mark.Pix[(y*n+x)*4+3] == 0 {
				mask[y*4+x/8] |= 1 << (7 - uint(x%8))
			}
		}
	}
	maskBitmap, _, _ := gdi.NewProc("CreateBitmap").Call(n, n, 1, 1, uintptr(unsafe.Pointer(&mask[0])))
	if maskBitmap == 0 {
		return
	}
	info := struct {
		icon        int32
		hotspotX    uint32
		hotspotY    uint32
		maskBitmap  uintptr
		colorBitmap uintptr
	}{icon: 1, maskBitmap: maskBitmap, colorBitmap: color}
	icon, _, _ := user.NewProc("CreateIconIndirect").Call(uintptr(unsafe.Pointer(&info)))
	if icon == 0 {
		return
	}
	user.NewProc("SendMessageW").Call(hwnd, 0x80, 0, icon) // ICON_SMALL
	user.NewProc("SendMessageW").Call(hwnd, 0x80, 1, icon) // ICON_BIG
}
