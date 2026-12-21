package main

import (
	"github.com/egoist/mygo"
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

// 主线程负责更新方向表，输入线程从原子字段读取最新选择。
func movePeer(from, to edge) {
	if from != to && peersByEdge[from] != nil {
		peersByEdge[from], peersByEdge[to] = peersByEdge[to], peersByEdge[from]
		for _, d := range []edge{from, to} {
			if peer := peersByEdge[d]; peer != nil {
				peer.direction = d
				peer.position.Store(int32(d))
			}
		}
	}
}

var (
	boardZoom                             int32 = 100
	boardPan                              point
	panning                               bool
	boardWindow, wholeButton, resetButton uintptr
	boardView                             viewport
	boardLocal                            screens
	dragging                              edge = -1
	dragOrigin                            point
	preview                               *route
	subclassDLL                           = syscall.NewLazyDLL("comctl32.dll")
	boardCallback                         = syscall.NewCallback(boardProc)
)

func routeFor(d edge) *route {
	if d.valid() {
		if peer := peersByEdge[d]; peer != nil {
			if l := peer.displays.Load(); l != nil {
				return l.route.Load()
			}
		}
	}
	return nil
}

func offline(d edge) bool {
	if d.valid() && peersByEdge[d] != nil {
		if l := peersByEdge[d].displays.Load(); l != nil {
			return l.offline.Load()
		}
	}
	return false
}

// 旧会话只有方向，预留主屏对应边的一个像素，防止两台设备抢同一出口。
func legacyEdges() screens {
	var list screens
	if len(boardLocal) == 0 {
		return nil
	}
	for i, peer := range peersByEdge {
		if peer == nil || peer.displays.Load() != nil {
			continue
		}
		d := edge(i)
		line, start, end := d.side(boardLocal[0])
		if d == top || d == left {
			line--
		}
		origin, size := d.xy(line, start), d.xy(1, end-start)
		list = append(list, monitor{X: origin.x, Y: origin.y, W: size.x, H: size.y})
	}
	return list
}

func occupiedExcept(except edge) screens {
	list := legacyEdges()
	for i := range peersByEdge {
		if edge(i) != except {
			if r := routeFor(edge(i)); r != nil {
				list = r.appendTo(list)
			}
		}
	}
	return list
}

func singlePeer() bool {
	count := 0
	for _, p := range peersByEdge {
		if p != nil {
			count++
		}
	}
	return count == 1
}

// 主线程串行整理多台设备的位置，输入线程只读取已提交的快照。
func rebuildBoard() {
	cancelDrag()
	boardLocal = windowsScreens()
	occupied := legacyEdges()
	one := singlePeer()
	for _, p := range peersByEdge {
		if p != nil {
			l := p.displays.Load()
			if l == nil {
				continue
			}
			r := l.restore(p.direction, occupied, one)
			l.route.Store(r)
			if r != nil {
				occupied = r.appendTo(occupied)
			}
		}
	}
	refreshBoard()
}

func screenNotification() {
	mygo.RunOnMain(func() {
		if !closing {
			rebuildBoard()
		}
	})
}

func refreshBoard() {
	if windowsBoardCanvas.Valid() {
		windowsBoardCanvas.Repaint()
	}
	if boardWindow == 0 {
		return
	}
	r := routeFor(direction)
	var available, canScale, checked uintptr
	if r != nil && current == nil && !offline(direction) {
		available = 1
		if singlePeer() {
			canScale = 1
		}
		if r.whole {
			checked = 1
		}
	}
	enable.Call(resetButton, available)
	enable.Call(wholeButton, canScale)
	sendMessage.Call(wholeButton, 0xf1, checked, 0)
	user.NewProc("InvalidateRect").Call(boardWindow, 0, 0)
}

func commitBoard(r *route) {
	if r == nil || current != nil || controlling.Load() {
		return
	}
	peer := peersByEdge[direction]
	if peer == nil {
		return
	}
	l := peer.displays.Load()
	if l == nil || l.offline.Load() || l.local.Load() != r.local || l.remote.Load() != r.remote {
		return
	}
	l.route.Store(r)
	if err := l.save(r); err != nil {
		update("排列已生效，保存失败", false)
		return
	}
	update("已保存  ·  "+peer.host+"  "+edgeNames[r.paths[0].side], false)
}

func placeSelected(d edge) {
	if r := routeFor(direction); r != nil {
		commitBoard(r.shifted(centered(*r.local, *r.remote, d), occupiedExcept(direction)))
	}
}

// 缩放以自动适应的比例为基准。放大后可拖动本机或空白区域平移视口。
func zoomBoard(step int32) {
	if dragging.valid() || panning {
		return
	}
	if step == 0 {
		boardZoom = 100
		boardPan = point{}
	} else {
		boardZoom = clamp(boardZoom+step, 50, 400)
	}
	user.NewProc("SetFocus").Call(boardWindow)
	refreshBoard()
}

func boardViewport(list screens, box rect32) viewport {
	v := fit(list, box.right, box.bottom, pixels(24))
	v.scale *= float64(boardZoom) / 100
	center := point{box.right / 2, box.bottom / 2}
	extent := list.extent()
	limitX := max(0, int32(v.scale*float64(extent.W)/2)-pixels(24))
	limitY := max(0, int32(v.scale*float64(extent.H)/2)-pixels(24))
	boardPan = point{clamp(boardPan.x, -limitX, limitX), clamp(boardPan.y, -limitY, limitY)}
	v.origin = point{}
	v.origin = center.add(boardPan).sub(v.project(extent.center()))
	return v
}

func cancelDrag() {
	if dragging.valid() || panning {
		panning = false
		dragging = -1
		preview = nil
		user.NewProc("ReleaseCapture").Call()
		refreshBoard()
	}
}

func beginDrag(pos point) {
	if current != nil || controlling.Load() || boardView.scale == 0 {
		return
	}
	user.NewProc("SetFocus").Call(boardWindow)
	world := boardView.delta(pos.sub(boardView.origin))
	for i := range peersByEdge {
		d := edge(i)
		r := routeFor(d)
		if r == nil || offline(d) {
			continue
		}
		if _, ok := (*r.remote).at(world.sub(r.offset)); !ok {
			continue
		}
		direction = d
		update("已选中  ·  "+peersByEdge[d].host, false)
		sendMessage.Call(layoutList, cbSetCurSel, uintptr(d), 0)
		dragging = d
		dragOrigin = pos
		preview = r
		user.NewProc("SetCapture").Call(boardWindow)
		refreshBoard()
		return
	}
	if boardZoom > 100 {
		panning = true
		dragOrigin = pos
		user.NewProc("SetCapture").Call(boardWindow)
	}
}

func dragTo(pos point) {
	r := routeFor(dragging)
	if r == nil {
		return
	}
	want := r.offset.add(boardView.delta(pos.sub(dragOrigin)))
	preview = r.shifted(want, occupiedExcept(dragging))
	refreshBoard()
}

func boardProc(hwnd, msg, w, l, id, data uintptr) uintptr {
	pos := point{int32(int16(l)), int32(int16(l >> 16))}
	switch msg {
	case 0x87:
		return 1 // DLGC_WANTARROWS
	case 0x201:
		beginDrag(pos)
		return 0
	case 0x20a:
		if int16(w>>16) > 0 {
			zoomBoard(25)
		} else {
			zoomBoard(-25)
		}
		return 0
	case 0x200:
		if panning {
			boardPan = boardPan.add(pos.sub(dragOrigin))
			dragOrigin = pos
			refreshBoard()
		}
		if dragging.valid() {
			dragTo(pos)
		}
		return 0
	case 0x202:
		if panning {
			cancelDrag()
			return 0
		}
		if dragging.valid() {
			dragTo(pos)
			r := preview
			old := routeFor(dragging)
			cancelDrag()
			if r != old {
				commitBoard(r)
			}
		}
		return 0
	case 0x215:
		cancelDrag()
	case 0x100:
		if w == 27 {
			cancelDrag()
			return 0
		}
		if w >= 37 && w <= 40 && !dragging.valid() {
			d := [4]edge{left, top, right, bottom}[w-37]
			ctrl, _, _ := keyState.Call(17)
			if r := routeFor(direction); r != nil {
				if ctrl&0x8000 != 0 {
					placeSelected(d)
				} else {
					step := int32(1)
					if d == left || d == top {
						step = -step
					}
					commitBoard(r.shifted(r.offset.add(d.xy(step, 0)), occupiedExcept(direction)))
				}
			} else if peer := peersByEdge[direction]; peer != nil && peer.displays.Load() == nil && ctrl&0x8000 != 0 && current == nil && !controlling.Load() {
				// 旧协议没有显示器列表，仍允许在四个方向之间移动或交换。
				movePeer(direction, d)
				direction = d
				syncSlots()
				rebuildBoard()
				selectDirection()
			}
			return 0
		}
	case 7, 8:
		refreshBoard()
	}
	v, _, _ := subclassDLL.NewProc("DefSubclassProc").Call(hwnd, msg, w, l)
	return v
}
