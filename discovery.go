package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	beaconPrefix   = "GoTwinDesk/1 "
	beaconInterval = 3 * time.Second
	peerTTL        = 4 * beaconInterval
	maxPeers       = 64
)

type peer struct {
	ip   netip.Addr
	name string
}

// 按网卡计算子网广播地址，避免多网卡机器仅在默认路由上广播。
func broadcastAddress(n *net.IPNet) net.IP {
	ip := n.IP.To4()
	ones, bits := n.Mask.Size()
	if ip == nil || !ip.IsPrivate() || bits != 32 || ones < 1 || ones > 30 {
		return nil
	}
	result := make(net.IP, 4)
	for i, b := range ip {
		result[i] = b | ^n.Mask[i]
	}
	return result
}

// 只有等待连接的接收端发送公告。广播失败时 TCP 手动连接仍然可用。
func announce(ctx context.Context) {
	name, _ := os.Hostname()
	if name == "" {
		name = "TwinDesk"
	}
	// 设备名仅用于显示。统一过滤控制字符并按协议字节上限截断，避免手机自定义名称
	// 含空格、中文或 emoji 时被接收端误判为无效公告。
	name = printablePeerName(name)
	packet := []byte(beaconPrefix + name)
	socket, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return
	}
	defer socket.Close()
	tick := time.NewTicker(beaconInterval)
	defer tick.Stop()
	for ctx.Err() == nil {
		addresses, _ := net.InterfaceAddrs()
		for _, addr := range addresses {
			subnet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			dest := broadcastAddress(subnet)
			if dest == nil {
				continue
			}
			socket.WriteToUDP(packet, &net.UDPAddr{IP: dest, Port: port})
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// 公告只提供显示名。连接地址取自 UDP 源地址，身份由后续 TLS 配对确认。
func parsePeer(packet []byte, ip netip.Addr) (peer, bool) {
	if !ip.Is4() || !ip.IsPrivate() || len(packet) > len(beaconPrefix)+63 || !utf8.Valid(packet) {
		return peer{}, false
	}
	name, ok := strings.CutPrefix(string(packet), beaconPrefix)
	if !ok || name == "" || strings.TrimSpace(name) != name {
		return peer{}, false
	}
	for _, r := range name {
		if !unicode.IsPrint(r) {
			return peer{}, false
		}
	}
	return peer{ip, name}, true
}

// 名称在公告中只是展示数据，保留所有可打印 Unicode 字符；逐 rune 截断可避免
// 切开 UTF-8 多字节字符，控制字符则过滤掉以保持列表显示安全。
func printablePeerName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, name))
	var b strings.Builder
	for _, r := range name {
		if b.Len()+utf8.RuneLen(r) > 63 {
			break
		}
		b.WriteRune(r)
	}
	if b.Len() == 0 {
		return "TwinDesk"
	}
	return b.String()
}

// 仅在空闲窗口可见时监听。限制列表长度，只在设备增减或更名时刷新控件。
func discover(socket *net.UDPConn, notify func([]peer)) error {
	lastSeen := make(map[netip.Addr]time.Time)
	// 本机作为接收端广播时，发现套接字也会收到自己的广播；排除所有本机 IPv4，
	// 并结合公告名辨认本机发出的包，避免把其他设备或测试报文误当作自身广播。
	local := make(map[netip.Addr]struct{})
	localName, _ := os.Hostname()
	if localName == "" {
		localName = "TwinDesk"
	}
	localName = printablePeerName(localName)
	if addresses, err := net.InterfaceAddrs(); err == nil {
		for _, address := range addresses {
			if ipNet, ok := address.(*net.IPNet); ok {
				if ip, ok := netip.AddrFromSlice(ipNet.IP.To4()); ok {
					local[ip] = struct{}{}
				}
			}
		}
	}
	var peers []peer
	var buf [128]byte
	nextSweep := time.Now().Add(beaconInterval)
	for {
		socket.SetReadDeadline(nextSweep)
		n, from, err := socket.ReadFromUDPAddrPort(buf[:])
		// Windows 对超长报文返回 WSAEMSGSIZE，忽略单个无效报文即可。
		if err != nil && !os.IsTimeout(err) && !errors.Is(err, syscall.Errno(10040)) {
			return err
		}
		if err != nil {
			n = 0
		}
		now := time.Now()
		changed := false
		if !now.Before(nextSweep) {
			peers = slices.DeleteFunc(peers, func(p peer) bool {
				if now.Sub(lastSeen[p.ip]) < peerTTL {
					return false
				}
				delete(lastSeen, p.ip)
				changed = true
				return true
			})
			nextSweep = now.Add(beaconInterval)
		}
		if p, ok := parsePeer(buf[:n], from.Addr()); ok {
			if _, self := local[p.ip]; !self || p.name != localName {
				i := slices.IndexFunc(peers, func(other peer) bool { return other.ip == p.ip })
				if i >= 0 {
					lastSeen[p.ip] = now
					if peers[i] != p {
						peers[i] = p
						changed = true
					}
				} else if len(peers) < maxPeers {
					lastSeen[p.ip] = now
					peers = append(peers, p)
					changed = true
				}
			}
		}
		if changed {
			notify(slices.Clone(peers))
		}
	}
}
