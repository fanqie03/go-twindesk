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

// 改过 brand.go 之后跑 BRAND_ASSET=1 go test -run TestBrandAssets，
// 重新生成 mygo 打包用的 assets/icon.png（Windows exe 图标与 Android 启动图标同源）。
func TestBrandAssets(t *testing.T) {
	if os.Getenv("BRAND_ASSET") == "" {
		t.Skip("set BRAND_ASSET=1 to rewrite assets/icon.png")
	}
	img := brandImage(1024)
	f, err := os.Create("assets/icon.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
