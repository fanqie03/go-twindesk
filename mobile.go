//go:build ios || android

package main

// 移动端使用前台触控板模式，接收端仅由桌面平台提供。
func receiverControls(*panel) {}
