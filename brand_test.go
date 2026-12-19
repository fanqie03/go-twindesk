package main

import "testing"

// 品牌图形是三处 UI 共用的唯一来源：圆角外侧必须透明，中间是品牌蓝。
func TestBrandImage(t *testing.T) {
	img := brandImage(96)
	if got := img.Bounds().Dx(); got != 96 {
		t.Fatalf("width = %d, want 96", got)
	}
	if corner := img.RGBAAt(0, 0); corner.A != 0 {
		t.Fatalf("corner alpha = %d, want transparent", corner.A)
	}
	center := img.RGBAAt(48, 48)
	if center.A != 255 || center.B < 200 || center.R > 60 {
		t.Fatalf("center = %v, want brand blue", center)
	}
}
