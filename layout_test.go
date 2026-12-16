package main

import (
	"net"
	"net/netip"
	"testing"
	"time"
)

// 两块屏幕尺寸和宽高比不同，沿边位置应保持在同一比例处。
func TestCrossEdges(t *testing.T) {
	local, remote := point{1919, 1079}, point{1199, 1599}
	for _, tc := range []struct {
		d           edge
		start, want point
	}{
		{right, point{1919, 540}, point{8, 800}},
		{left, point{0, 540}, point{1191, 800}},
		{bottom, point{960, 1079}, point{600, 8}},
		{top, point{960, 0}, point{600, 1591}},
	} {
		d := tc.d
		if d.distance(tc.start, local) != 0 {
			t.Fatal("未命中边缘", d)
		}
		entry := d.opposite()
		p := entry.position(d.ratio(tc.start, local), 8, remote)
		if entry.distance(p, remote) != 8 || p.x < tc.want.x-1 || p.x > tc.want.x+1 || p.y < tc.want.y-1 || p.y > tc.want.y+1 {
			t.Errorf("%v: %v, want %v", d, p, tc.want)
		}
		home := d.position(entry.ratio(p, remote), 24, local)
		if d.distance(home, local) != 24 || entry.opposite() != d {
			t.Errorf("返回错误: %v", home)
		}
	}
}
func TestLayoutPersistence(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	if loadLayout() != right {
		t.Fatal("默认方向")
	}
	for _, d := range []edge{left, bottom, top, right} {
		if err := saveLayout(d); err != nil {
			t.Fatal(err)
		}
		if loadLayout() != d {
			t.Fatal("恢复方向失败", d)
		}
	}
}
func TestDiscovery(t *testing.T) {
	addr := &net.IPNet{IP: net.IPv4(192, 168, 6, 100), Mask: net.CIDRMask(23, 32)}
	if ip := broadcastAddress(addr); ip.String() != "192.168.7.255" {
		t.Fatal(ip)
	}
	ip := netip.MustParseAddr("192.168.6.100")
	packet := []byte(beaconPrefix + "工作站-1")
	if p, ok := parsePeer(packet, ip); !ok || p.name != "工作站-1" || p.ip != ip {
		t.Fatal(p)
	}
	for _, invalid := range []string{"other", beaconPrefix, beaconPrefix + "a\x00b", beaconPrefix + "a\nb"} {
		if _, ok := parsePeer([]byte(invalid), ip); ok {
			t.Error(invalid)
		}
	}
	if _, ok := parsePeer(packet, netip.MustParseAddr("203.0.113.1")); ok {
		t.Fatal("接受了公网公告")
	}
}
func TestFrameRoundTrip(t *testing.T) {
	for _, e := range []event{{motion, -7, 250}, {button, 2048, -120}, {enter, 65535, int32(top)}} {
		var buf [12]byte
		e.encode(&buf)
		if decodeFrame(&buf) != e {
			t.Fatal(e)
		}
	}
}

// 用本机私网地址自发自收，验证 UDP 发现的实际读包和停止行为。
func TestLocalDiscovery(t *testing.T) {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	var ip net.IP
	for _, addr := range addresses {
		if n, ok := addr.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			ip = n.IP
			break
		}
	}
	if ip == nil {
		t.Skip("没有可用的私网 IPv4 地址")
	}
	sock, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
	if err != nil {
		t.Fatal(err)
	}
	defer sock.Close()
	updates := make(chan []peer, 1)
	done := make(chan error, 1)
	go func() { done <- discover(sock, func(list []peer) { updates <- list }) }()
	if _, err := sock.WriteToUDP([]byte(beaconPrefix+"Desk-A"), sock.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	select {
	case list := <-updates:
		if len(list) != 1 || list[0].name != "Desk-A" || list[0].ip.String() != ip.String() {
			t.Fatal(list)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("未收到设备公告")
	}
	sock.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("关闭后仍在监听")
	}
}
