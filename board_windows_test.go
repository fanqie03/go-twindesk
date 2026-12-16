package main

import "testing"

// 同时交换两个在线会话，以及将会话拖到空闲边，都应保留原连接和按键队列。
func TestBoardSwap(t *testing.T) {
	previous := peersByEdge
	defer func() { peersByEdge = previous }()
	a, b := &session{direction: left}, &session{direction: top}
	peersByEdge = [4]*session{left: a, top: b}
	movePeer(left, top)
	if peersByEdge[top] != a || peersByEdge[left] != b || a.direction != top || b.direction != left || edge(a.position.Load()) != top || edge(b.position.Load()) != left {
		t.Fatal("交换后位置不一致")
	}
	movePeer(top, right)
	if peersByEdge[right] != a || peersByEdge[top] != nil || a.direction != right || edge(a.position.Load()) != right {
		t.Fatal("移动后位置不一致")
	}
}
