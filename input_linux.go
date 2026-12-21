//go:build linux && !android

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	uiSetEvbit   = 0x40045564
	uiSetKeybit  = 0x40045565
	uiSetRelbit  = 0x40045566
	uiDevCreate  = 0x5501
	uiDevDestroy = 0x5502
	uiEvSyn      = 0
	uiEvKey      = 1
	uiEvRel      = 2
	uiSynReport  = 0
	uiRelX       = 0
	uiRelY       = 1
	uiRelWheel   = 8
	uiRelHWheel  = 6
	uiBtnLeft    = 0x110
	uiBtnRight   = 0x111
	uiBtnMiddle  = 0x112
	uiBtnSide    = 0x113
	uiBtnExtra   = 0x114
)

type inputEventLinux struct {
	Sec, Usec  int64
	Type, Code uint16
	Value      int32
}

var linuxLetters = [26]uint16{30, 48, 46, 32, 18, 33, 34, 35, 23, 36, 37, 38, 50, 49, 24, 25, 16, 19, 31, 20, 22, 47, 17, 45, 21, 44}

// Linux 键盘映射按常用 USB HID/evdev 码转换；协议仍沿用 Windows 虚拟键码，
// 因而不改帧格式，也能让旧版 Android/Windows 对端连接 Linux 接收端。
func linuxKey(vk int32) uint16 {
	switch {
	case vk >= 0x41 && vk <= 0x5a:
		return linuxLetters[vk-0x41]
	case vk >= 0x31 && vk <= 0x39:
		return uint16(2 + vk - 0x31)
	case vk == 0x30:
		return 11
	case vk >= 0x70 && vk <= 0x7b:
		return uint16(59 + vk - 0x70)
	}
	switch vk {
	case 8:
		return 14
	case 9:
		return 15
	case 13:
		return 28
	case 16:
		return 42
	case 17:
		return 29
	case 18:
		return 56
	case 20:
		return 58
	case 27:
		return 1
	case 32:
		return 57
	case 33:
		return 104
	case 34:
		return 109
	case 35:
		return 107
	case 36:
		return 102
	case 37:
		return 105
	case 38:
		return 103
	case 39:
		return 106
	case 40:
		return 108
	case 45:
		return 110
	case 46:
		return 111
	case 91:
		return 125
	case 92:
		return 126
	case 93:
		return 127
	case 160, 161:
		return 42
	case 162, 163:
		return 29
	case 164, 165:
		return 56
	case 186:
		return 39
	case 187:
		return 13
	case 188:
		return 51
	case 189:
		return 12
	case 190:
		return 52
	case 191:
		return 53
	case 192:
		return 41
	case 219:
		return 26
	case 220:
		return 43
	case 221:
		return 27
	case 222:
		return 40
	}
	return 0
}

// uinput 只接收按键码，没有跨桌面的“输入 Unicode”接口；ASCII 文本按常见 US 键位
// 转成按键事件，其他字符由桌面触控板的按键发送能力处理。
func linuxRune(r rune) (uint16, bool, bool) {
	if r >= 'a' && r <= 'z' {
		return linuxKey(int32(r - 'a' + 'A')), false, true
	}
	if r >= 'A' && r <= 'Z' {
		return linuxKey(int32(r)), true, true
	}
	if r >= '1' && r <= '9' {
		return uint16(2 + r - '1'), false, true
	}
	if r == '0' {
		return 11, false, true
	}
	plain := map[rune]uint16{' ': 57, '\n': 28, '\t': 15, '-': 12, '=': 13, '[': 26, ']': 27, '\\': 43, ';': 39, '\'': 40, ',': 51, '.': 52, '/': 53, '`': 41}
	if code, ok := plain[r]; ok {
		return code, false, true
	}
	shifted := map[rune]uint16{'!': 2, '@': 3, '#': 4, '$': 5, '%': 6, '^': 7, '&': 8, '*': 9, '(': 10, ')': 11, '_': 12, '+': 13, '{': 26, '}': 27, '|': 43, ':': 39, '"': 40, '<': 51, '>': 52, '?': 53, '~': 41}
	code, ok := shifted[r]
	return code, true, ok
}

func uinput() (*os.File, error) {
	f, err := os.OpenFile("/dev/uinput", os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("打开 /dev/uinput 失败（请启用 uinput 并配置用户权限；见 Linux 使用说明）: %w", err)
	}
	failed := true
	defer func() {
		if failed {
			f.Close()
		}
	}()
	for _, op := range [][2]uintptr{{uiSetEvbit, uiEvKey}, {uiSetEvbit, uiEvRel}, {uiSetKeybit, uiBtnLeft}, {uiSetKeybit, uiBtnRight}, {uiSetKeybit, uiBtnMiddle}, {uiSetKeybit, uiBtnSide}, {uiSetKeybit, uiBtnExtra}, {uiSetRelbit, uiRelX}, {uiSetRelbit, uiRelY}, {uiSetRelbit, uiRelWheel}, {uiSetRelbit, uiRelHWheel}} {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), op[0], op[1]); errno != 0 {
			return nil, errno
		}
	}
	for code := uintptr(1); code <= 255; code++ {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uiSetKeybit, code); errno != 0 {
			return nil, errno
		}
	}
	var desc [1116]byte // struct uinput_user_dev: 80-byte name followed by eight uint32 and 64×4 int32.
	copy(desc[:80], []byte("Go TwinDesk virtual keyboard and mouse"))
	binary.LittleEndian.PutUint16(desc[80:82], 0x03) // BUS_USB
	binary.LittleEndian.PutUint16(desc[82:84], 0x1d6b)
	binary.LittleEndian.PutUint16(desc[84:86], 0x0104)
	binary.LittleEndian.PutUint32(desc[88:92], 1)
	if _, err = f.Write(desc[:]); err != nil {
		return nil, err
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uiDevCreate, 0); errno != 0 {
		return nil, errno
	}
	failed = false
	return f, nil
}

func init() {
	hasReceiver = true
	detectTV = func(*ui.Signal[bool]) {}
	controllerControls = linuxControllerControls
	startDesktop = startLinuxDiscovery
	desktopBoard = linuxDesktopBoard
	desktopUI = true
}

// Linux 主控监听接收端已有的 UDP 公告；选择设备只填充地址，最终身份仍由 TLS 配对校验。
func startLinuxDiscovery(p *panel) {
	socket, err := net.ListenUDP("udp4", &net.UDPAddr{Port: port})
	if err != nil {
		p.status.Set("局域网自动发现不可用，请检查 UDP 24808；仍可手动输入 IP")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { cancel(); socket.Close() })
	go func() {
		err := discover(socket, func(list []peer) {
			options := make([]string, len(list))
			for i, item := range list {
				options[i] = item.name + "   ·   " + item.ip.String()
			}
			mygo.RunOnMain(func() {
				if ctx.Err() == nil {
					p.nearby.Set(strings.Join(options, "\n"))
				}
			})
		})
		if err != nil && ctx.Err() == nil {
			mygo.RunOnMain(func() { p.status.Set("局域网自动发现已停止，可手动输入 IP") })
		}
	}()
}

func linuxControllerControls(p *panel) {
	ui.Text("自动发现的等待连接设备").Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
	ui.Select(p.selectedNearby, func() []string {
		list := p.nearby.Get()
		if list == "" {
			return []string{"正在搜索局域网设备…"}
		}
		return strings.Split(list, "\n")
	}).Style(s.Width(s.Fill)).Disabled(func() bool { return p.connecting.Get() || p.busy.Get() })
	ui.Watch(p.selectedNearby.Get, func(value, _ string) {
		if i := strings.LastIndex(value, "   ·   "); i >= 0 {
			p.host.Set(value[i+len("   ·   "):])
		}
	})
}

func linuxDesktopBoard(p *panel) {
	card := s.Of(s.Width(s.Fill), s.Grow(1), s.Padding(24), s.Gap(20), s.Radius(18), s.Background(s.LightDark(s.Hex("#FFFFFF"), s.Hex("#1C2731"))))
	ui.Column().Style(card).Children(func() {
		ui.Text("屏幕排列").Style(s.FontSize(18), s.FontWeight(s.Bold))
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Gap(18), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(220), s.Height(150), s.Radius(12), s.Background(s.Palette.Surface)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
					ui.Text("本机屏幕").Style(s.FontSize(18), s.FontWeight(s.Bold))
					ui.Text("Linux · 触控板主控").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				})
			})
			ui.Show(p.ready.Get, func() {
				ui.Text("⟷").Style(s.FontSize(28), s.TextColor(s.Palette.Accent))
				ui.Box().Style(s.Width(220), s.Height(150), s.Radius(12), s.Background(s.Palette.Surface)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
						ui.Text(p.host.Get).Style(s.FontSize(18), s.FontWeight(s.Bold))
						ui.Text("对端屏幕").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					})
				})
			}, func() {
				ui.Text("尚未连接被控设备").Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.Text(func() string {
			if p.ready.Get() {
				return "已连接。Linux 当前通过触控板操作远端；实体键鼠跨屏切换暂不可用。"
			}
			return "选择左侧发现的设备，或输入 IPv4 地址连接。设备身份仍会通过 TLS 配对校验。"
		}).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
		ui.Text("局域网自动发现 · 可信设备 · TLS 1.3").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
}

func receiverControls(p *panel) {
	if !p.localAddressRequested {
		p.localAddressRequested = true
		go func() {
			var ips []string
			addrs, _ := net.InterfaceAddrs()
			for _, a := range addrs {
				if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
					ips = append(ips, n.IP.String())
				}
			}
			mygo.RunOnMain(func() {
				if p.localAddress != nil {
					p.localAddress.Set(strings.Join(ips, "   "))
				}
			})
		}()
	}
	ui.Text("局域网 IPv4").Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
	ui.Text(func() string {
		if p.localAddress == nil || p.localAddress.Get() == "" {
			return "正在读取网络地址…"
		}
		return p.localAddress.Get()
	}).Style(s.FontSize(16))
	ui.Button("作为被控设备等待连接").Style(s.Height(46)).OnClick(func() {
		p.busy.Set(true)
		go func() {
			f, err := uinput()
			if err != nil {
				mygo.RunOnMain(func() { p.busy.Set(false); p.status.Set(err.Error()) })
				return
			}
			syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uiDevDestroy, 0)
			f.Close()
			mygo.RunOnMain(func() {
				p.busy.Set(false)
				p.start("", func(ctx context.Context, in <-chan event, out chan<- event) error {
					mygo.RunOnMain(func() {
						p.ready.Set(true)
						p.connected.Set("主控设备已连接")
						p.status.Set("已连接主控机")
					})
					defer mygo.RunOnMain(func() { p.ready.Set(false); p.connected.Set("暂无连接") })
					return linuxReceive(ctx, in, out)
				})
				p.status.Set("等待主控机连接")
			})
		}()
	}).Disabled(func() bool { return p.busy.Get() || p.sessionActive.Get() })
	ui.Text("Linux 通过 /dev/uinput 注入键鼠，X11 与 Wayland 均可接收。字符输入使用常见 US 键位映射；非 ASCII 字符暂不支持。")
}

func linuxReceive(ctx context.Context, in <-chan event, out chan<- event) error {
	f, err := uinput()
	if err != nil {
		return err
	}
	defer func() { syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uiDevDestroy, 0); f.Close() }()
	held := make(map[uint16]bool)
	releaseAll := func() error {
		for code := range held {
			if err := writeLinuxEvent(f, uiEvKey, code, 0); err != nil {
				return err
			}
			delete(held, code)
		}
		for _, code := range []uint16{uiBtnLeft, uiBtnRight, uiBtnMiddle, uiBtnSide, uiBtnExtra} {
			if err := writeLinuxEvent(f, uiEvKey, code, 0); err != nil {
				return err
			}
		}
		return writeLinuxEvent(f, uiEvSyn, uiSynReport, 0)
	}
	defer func() {
		for code := range held {
			writeLinuxEvent(f, uiEvKey, code, 0)
		}
		for _, code := range []uint16{uiBtnLeft, uiBtnRight, uiBtnMiddle, uiBtnSide, uiBtnExtra} {
			writeLinuxEvent(f, uiEvKey, code, 0)
		}
	}()
	var enabled bool
	write := func(typ, code uint16, value int32) error { return writeLinuxEvent(f, typ, code, value) }
	tick := time.NewTicker(time.Second / 60)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		case e, ok := <-in:
			if !ok {
				return errors.New("输入通道已关闭")
			}
			switch e.Kind {
			case enter:
				enabled = true
			case leave:
				enabled = false
				if err := releaseAll(); err != nil {
					return err
				}
			case motion:
				if enabled {
					if err := write(uiEvRel, uiRelX, e.A); err != nil {
						return err
					}
					if err := write(uiEvRel, uiRelY, e.B); err != nil {
						return err
					}
					if err := write(uiEvSyn, uiSynReport, 0); err != nil {
						return err
					}
				}
			case button, key:
				if !enabled {
					continue
				}
				var code uint16
				value := int32(1)
				if e.Kind == key {
					code = linuxKey(e.A)
					if code == 0 {
						continue
					}
					if e.B&2 != 0 {
						value = 0
					}
				} else {
					switch e.A {
					case 2, 4:
						code = uiBtnLeft
					case 8, 16:
						code = uiBtnRight
					case 32, 64:
						code = uiBtnMiddle
					case 128, 256:
						code = uiBtnSide
						if e.B == 2 {
							code = uiBtnExtra
						}
					case 2048:
						delta := e.B / 120
						if delta == 0 {
							delta = e.B
						}
						if err := write(uiEvRel, uiRelWheel, delta); err != nil {
							return err
						}
						if err := write(uiEvSyn, uiSynReport, 0); err != nil {
							return err
						}
						continue
					case 4096:
						if err := write(uiEvRel, uiRelHWheel, e.B); err != nil {
							return err
						}
						if err := write(uiEvSyn, uiSynReport, 0); err != nil {
							return err
						}
						continue
					default:
						continue
					}
					if e.A == 4 || e.A == 16 || e.A == 64 || e.A == 256 {
						value = 0
					}
				}
				if err := write(uiEvKey, code, value); err != nil {
					return err
				}
				if value == 0 {
					delete(held, code)
				} else {
					held[code] = true
				}
				if err := write(uiEvSyn, uiSynReport, 0); err != nil {
					return err
				}
			case character:
				if !enabled {
					continue
				}
				code, shifted, ok := linuxRune(rune(e.A))
				if !ok {
					continue
				}
				if shifted {
					if err := write(uiEvKey, 42, 1); err != nil {
						return err
					}
					held[42] = true
					if err := write(uiEvSyn, uiSynReport, 0); err != nil {
						return err
					}
				}
				if err := write(uiEvKey, code, 1); err != nil {
					return err
				}
				held[code] = true
				if err := write(uiEvSyn, uiSynReport, 0); err != nil {
					return err
				}
				if err := write(uiEvKey, code, 0); err != nil {
					return err
				}
				delete(held, code)
				if err := write(uiEvSyn, uiSynReport, 0); err != nil {
					return err
				}
				if shifted {
					if err := write(uiEvKey, 42, 0); err != nil {
						return err
					}
					delete(held, 42)
					if err := write(uiEvSyn, uiSynReport, 0); err != nil {
						return err
					}
				}
			}
		}
	}
}

func writeLinuxEvent(f *os.File, typ, code uint16, value int32) error {
	now := time.Now()
	e := inputEventLinux{Sec: now.Unix(), Usec: int64(now.Nanosecond() / 1000), Type: typ, Code: code, Value: value}
	return binary.Write(f, binary.LittleEndian, &e)
}
