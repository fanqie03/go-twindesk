package main

import (
	"syscall"
	"unsafe"
)

var shell = syscall.NewLazyDLL("shell32.dll")

func selectedPeer() *session {
	if current != nil && current.host == "" {
		return current
	}
	return peersByEdge[direction]
}

func dropFile(handle uintptr) {
	defer shell.NewProc("DragFinish").Call(handle)
	query := shell.NewProc("DragQueryFileW")
	count, _, _ := query.Call(handle, 0xffffffff, 0, 0)
	if count != 1 {
		shareNotice("每次请拖入一个文件")
		return
	}
	length, _, _ := query.Call(handle, 0, 0, 0)
	path := make([]uint16, length+1)
	query.Call(handle, 0, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
	sendFileTo(selectedPeer(), syscall.UTF16ToString(path))
}

// 屏幕卡片是静态子窗口。点按选择方向，拖动已连接设备可以移动或交换位置。
var screenCards [4]uintptr
var dragging edge = -1

func refreshBoard() {
	for i, card := range screenCards {
		label := edgeNames[i]
		if edge(i) == direction {
			label = "● " + label
		}
		if peer := peersByEdge[i]; peer != nil {
			label += "\r\n" + peer.host
		} else {
			label += "\r\n空闲"
		}
		setText.Call(card, uintptr(unsafe.Pointer(wide(label))))
	}
}

func cardAtCursor() edge {
	p, ok := cursor()
	if !ok {
		return -1
	}
	for i, card := range screenCards {
		var r [4]int32
		ok, _, _ := user.NewProc("GetWindowRect").Call(card, uintptr(unsafe.Pointer(&r[0])))
		if ok != 0 && p.x >= r[0] && p.x < r[2] && p.y >= r[1] && p.y < r[3] {
			return edge(i)
		}
	}
	return -1
}

func beginDrag() {
	if current != nil || controlling.Load() {
		return
	}
	dragging = cardAtCursor()
	if dragging.valid() {
		user.NewProc("SetCapture").Call(window)
	}
}

func finishDrag() {
	from, to := dragging, cardAtCursor()
	dragging = -1
	user.NewProc("ReleaseCapture").Call()
	if !from.valid() || !to.valid() || current != nil || controlling.Load() {
		return
	}
	if from != to && peersByEdge[from] != nil {
		peersByEdge[from], peersByEdge[to] = peersByEdge[to], peersByEdge[from]
		for _, d := range []edge{from, to} {
			if peer := peersByEdge[d]; peer != nil {
				peer.direction = d
				peer.position.Store(int32(d))
			}
		}
	}
	sendMessage.Call(layoutList, cbSetCurSel, uintptr(to), 0)
	selectDirection()
}
