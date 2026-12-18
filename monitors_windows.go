package main

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

var (
	monitorMu    sync.Mutex
	monitorCache screens
	enumMonitors = user.NewProc("EnumDisplayMonitors")
	getMonitor   = user.NewProc("GetMonitorInfoW")
	monitorDPI   = syscall.NewLazyDLL("shcore.dll").NewProc("GetDpiForMonitor")
	enumCallback = syscall.NewCallback(collectMonitor)
)

func init() { enumerateScreens = windowsScreens }

// EnumDisplayMonitors 同步回调，枚举期间持有锁。已发布切片不会再写入。
func collectMonitor(handle, dc, rect, data uintptr) uintptr {
	var info struct {
		Size         uint32
		Bounds, Work rect32
		Flags        uint32
	}
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := getMonitor.Call(handle, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return 1
	}
	var dx, dy uint32
	scale := int32(100)
	if monitorDPI.Find() == nil {
		result, _, _ := monitorDPI.Call(handle, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy)))
		if result == 0 && dx > 0 {
			scale = int32((dx*100 + 48) / 96)
		}
	}
	r := info.Bounds
	m := monitor{uint32(handle), r.left, r.top, r.right - r.left, r.bottom - r.top, scale}
	monitorCache = append(monitorCache, m)
	if info.Flags&1 != 0 {
		i := len(monitorCache) - 1
		monitorCache[0], monitorCache[i] = monitorCache[i], monitorCache[0]
	}
	return 1
}

func invalidateScreens() {
	monitorMu.Lock()
	monitorCache = nil
	monitorMu.Unlock()
}
func windowsScreens() screens {
	monitorMu.Lock()
	defer monitorMu.Unlock()
	if len(monitorCache) == 0 {
		restore := physicalCoordinates()
		defer restore()
		enumMonitors.Call(0, 0, enumCallback, 0)
		monitorCache = monitorCache.normalized()
		if len(monitorCache) == 0 {
			size := bounds()
			return screens{{1, 0, 0, size.x + 1, size.y + 1, 100}}
		}
	}
	return monitorCache
}

// 仅在输入线程和枚举期间启用每显示器 DPI 感知，避免影响 MyGo 窗口布局。
func physicalCoordinates() func() {
	runtime.LockOSThread()
	set := user.NewProc("SetThreadDpiAwarenessContext")
	previous, _, _ := set.Call(^uintptr(3))
	return func() {
		if previous != 0 {
			set.Call(previous)
		}
		runtime.UnlockOSThread()
	}
}
