package main

import (
	"image/png"
	"os"
	"testing"
)

// 品牌图形是四处 UI 共用的唯一来源：圆角外侧透明，底板是站点 logo 的深墨绿。
func TestBrandImage(t *testing.T) {
	img := brandImage(96)
	if got := img.Bounds().Dx(); got != 96 {
		t.Fatalf("width = %d, want 96", got)
	}
	if corner := img.RGBAAt(0, 0); corner.A != 0 {
		t.Fatalf("corner alpha = %d, want transparent", corner.A)
	}
	// (30,30) 落在本机屏幕内部、离描边足够远，应为底板墨绿 #112b36。
	plate := img.RGBAAt(30, 30)
	if plate.A != 255 || plate.R > 40 || plate.G < 30 || plate.G > 70 || plate.B < 40 || plate.B > 80 {
		t.Fatalf("plate = %v, want #112b36", plate)
	}
}

// 便于人工核对：go test -run TestBrandPreview 会把几种尺寸写到 TEMP。
func TestBrandPreview(t *testing.T) {
	if os.Getenv("BRAND_PREVIEW") == "" {
		t.Skip("set BRAND_PREVIEW=1 to dump previews")
	}
	for _, size := range []int{128, 48, 32, 16} {
		f, err := os.Create(os.TempDir() + "/brand-" + itoa(size) + ".png")
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, brandImage(size)); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}

func itoa(v int) string {
	if v < 10 {
		return string(rune('0' + v))
	}
	return itoa(v/10) + string(rune('0'+v%10))
}
