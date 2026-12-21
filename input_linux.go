//go:build linux && !android

package main

import (
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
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
	uiSetAbsbit  = 0x40045567
	uiEvAbs      = 3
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
	case vk == 0x7a || vk == 0x7b:
		return uint16(87 + vk - 0x7a)
	case vk >= 0x70 && vk <= 0x79:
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

// 两个后端都只接收按键码，没有跨桌面的“输入 Unicode”接口；ASCII 文本按常见 US 键位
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

// 两个后端共用 evdev 键码和释放逻辑，在 SYN_REPORT 时提交输入。
type linuxInput interface {
	write(typ, code uint16, value int32) error
	close()
	desktop() point
	position(last point) point
	moveTo(pos, size point) error
}

type virtualInput struct {
	*os.File
	absolute *os.File
}

// Wayland 不公开全局光标位置。实体跨屏使用独立的绝对坐标设备，
// 让合成器和返回边界使用同一坐标；触控板继续走原来的相对设备。
func (f virtualInput) desktop() point {
	ds := mygo.Screen.Displays()
	if len(ds) == 0 {
		return point{1919, 1079}
	}
	area := ds[0].Bounds
	x, y, r, b := area.X, area.Y, area.X+area.Width, area.Y+area.Height
	for _, d := range ds[1:] {
		a := d.Bounds
		x, y = min(x, a.X), min(y, a.Y)
		r, b = max(r, a.X+a.Width), max(b, a.Y+a.Height)
	}
	return point{max(1, int32(r-x)-1), max(1, int32(b-y)-1)}
}
func (f virtualInput) position(last point) point { return last }
func (f virtualInput) moveTo(pos, size point) error {
	// 两种 Linux 目标架构的 input_event 都是 24 字节。时间戳留零，由内核
	// 填入当前时间。两轴与 SYN_REPORT 一次提交，避免逐事件反射编码和系统调用。
	var frame [3 * 24]byte
	for axis, value := range [2]int32{proportional(pos.x, size.x), proportional(pos.y, size.y)} {
		offset := axis*24 + 16
		binary.LittleEndian.PutUint16(frame[offset:], uiEvAbs)
		binary.LittleEndian.PutUint16(frame[offset+2:], uint16(axis))
		binary.LittleEndian.PutUint32(frame[offset+4:], uint32(value))
	}
	// 最后一个全零事件即 EV_SYN / SYN_REPORT。
	_, err := f.absolute.Write(frame[:])
	return err
}

func (f virtualInput) close() {
	for _, file := range []*os.File{f.absolute, f.File} {
		syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), uiDevDestroy, 0)
		file.Close()
	}
}

func openLinuxInput() (linuxInput, error) {
	// Wayland 下的 DISPLAY 可能指向 XWayland，无法控制原生 Wayland 窗口。
	if os.Getenv("DISPLAY") != "" && os.Getenv("WAYLAND_DISPLAY") == "" && os.Getenv("XDG_SESSION_TYPE") != "wayland" {
		if x := openXTest(); x != nil {
			return x, nil
		}
	}

	relative, err := createVirtual(false)
	if err != nil {
		return nil, err
	}
	absolute, err := createVirtual(true)
	if err != nil {
		relative.Close()
		return nil, err
	}
	return virtualInput{relative, absolute}, nil
}

func createVirtual(absolute bool) (*os.File, error) {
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
	ops := [][2]uintptr{{uiSetEvbit, uiEvKey}, {uiSetKeybit, uiBtnLeft}, {uiSetKeybit, uiBtnRight}, {uiSetKeybit, uiBtnMiddle}}
	if absolute {
		ops = append(ops, [2]uintptr{uiSetEvbit, uiEvAbs}, [2]uintptr{uiSetAbsbit, 0}, [2]uintptr{uiSetAbsbit, 1})
	} else {
		ops = append(ops, [2]uintptr{uiSetEvbit, uiEvRel}, [2]uintptr{uiSetKeybit, uiBtnSide}, [2]uintptr{uiSetKeybit, uiBtnExtra})
		for _, axis := range []uintptr{uiRelX, uiRelY, uiRelWheel, uiRelHWheel} {
			ops = append(ops, [2]uintptr{uiSetRelbit, axis})
		}
		for code := uintptr(1); code <= 255; code++ {
			if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uiSetKeybit, code); errno != 0 {
				return nil, errno
			}
		}
	}
	for _, op := range ops {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), op[0], op[1]); errno != 0 {
			return nil, errno
		}
	}
	var desc [1116]byte // struct uinput_user_dev: 80-byte name followed by eight uint32 and 64×4 int32.
	if absolute {
		copy(desc[:80], "Go TwinDesk absolute pointer")
		// uinput_user_dev 的 absmax[ABS_X/Y] 紧跟 80 字节名称、input_id 和 ff_effects_max。
		binary.LittleEndian.PutUint32(desc[92:96], 65535)
		binary.LittleEndian.PutUint32(desc[96:100], 65535)
	} else {
		copy(desc[:80], "Go TwinDesk virtual keyboard and mouse")
	}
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
	c := ui.Current()
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	needsAccess := ui.NewSignal(false)
	showCursor := ui.NewSignal(true)
	disabled := func() bool { return p.connecting.Get() || p.sessionActive.Get() }
	start := func(authorize bool) {
		if disabled() {
			return
		}
		// busy 会卸载整个桌面面板，权限检查期间只锁定连接入口。
		p.connecting.Set(true)
		p.status.Set("正在检查键鼠输入权限…")
		if authorize {
			p.status.Set("请在系统授权窗口中确认配置虚拟键鼠权限")
		}
		go func() {
			name, fixable, err := prepareLinuxInput(ctx, authorize)
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				p.connecting.Set(false)
				needsAccess.Set(fixable)
				if err != nil {
					p.status.Set(err.Error())
					return
				}
				withCursor := showCursor.Peek()
				p.start("", func(ctx context.Context, in <-chan event, out chan<- event) error {
					device, err := openLinuxInput()
					if err != nil {
						return err
					}
					defer device.close()
					var marker *cursorPainter
					info := name
					if withCursor {
						window, err := newCursorMarker()
						if err != nil {
							info += " · 辅助光标不可用（" + err.Error() + "）"
						} else {
							marker = startCursorPainter(window)
							defer marker.close()
							info += " · 辅助光标已启用"
						}
					}
					mygo.RunOnMain(func() {
						p.ready.Set(true)
						p.connected.Set("主控设备已连接 · " + info)
						p.status.Set("已连接主控机")
					})
					defer mygo.RunOnMain(func() { p.ready.Set(false); p.connected.Set("暂无连接") })
					return linuxReceive(ctx, in, out, device, marker)
				})
				p.connected.Set("输入方式 · " + name)
			})
		}()
	}
	ui.Checkbox(showCursor, "跨屏时显示辅助光标").Disabled(disabled)
	ui.Button("作为被控设备等待连接").Style(s.Height(46)).OnClick(func() { start(false) }).Disabled(disabled)
	ui.Show(needsAccess.Get, func() {
		ui.Text("需要管理员授权，将当前用户加入 uinput 组以模拟键鼠输入。")
		ui.PrimaryButton("一键授权并重试").Style(s.Height(42)).OnClick(func() { start(true) }).Disabled(disabled)
	})
	ui.Text("X11 优先使用 XTest，Wayland 使用 uinput。文本输入支持 US 键位的 ASCII 字符。")
}

// 内嵌随包脚本，避免以管理员身份执行解压目录中可能被替换的文件。
//
//go:embed scripts/setup-linux-uinput.sh
var setupLinuxInput string

// savedLinuxSetupScript 把内嵌脚本落到临时文件，供 pkexec 不可用时手动执行。
// 应用经 install.sh 装进用户目录后安装包里没有这个脚本，所以不能提示"在解压目录运行"。
// 写不出来时返回空串，由调用方退回一句不含路径的提示。
func savedLinuxSetupScript() string {
	path := filepath.Join(os.TempDir(), "twindesk-setup-linux-uinput.sh")
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(setupLinuxInput, "\r\n", "\n")), 0o755); err != nil {
		return ""
	}
	return path
}

func prepareLinuxInput(ctx context.Context, authorize bool) (string, bool, error) {
	if authorize {
		script := strings.ReplaceAll(setupLinuxInput, "\r\n", "\n")
		err := exec.CommandContext(ctx, "/usr/bin/pkexec", "/bin/sh", "-c", script).Run()
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() == 126 {
				return "", true, errors.New("已取消授权，可重新尝试")
			}
			if hint := savedLinuxSetupScript(); hint != "" {
				return "", true, errors.New("系统授权失败：请确认 pkexec 可用，或在终端执行 sudo sh " + hint + " 后重新登录")
			}
			return "", true, errors.New("系统授权失败：请确认 pkexec 可用，再点「一键授权并重试」")
		}
	}
	// 等待连接时不持有虚拟设备，配对通过后为每次会话重新打开。
	device, err := openLinuxInput()
	if err != nil {
		if errors.Is(err, os.ErrPermission) || errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENODEV) {
			if authorize && errors.Is(err, os.ErrPermission) {
				return "", false, errors.New("权限已配置，请注销桌面并重新登录后再试")
			}
			return "", true, errors.New("无法访问 /dev/uinput，请点击「一键授权并重试」")
		}
		return "", false, fmt.Errorf("初始化键鼠失败：%w", err)
	}
	device.close()
	if _, ok := device.(*xTestInput); ok {
		return "XTest", false, nil
	}
	return "uinput", false, nil
}

func linuxReceive(ctx context.Context, in <-chan event, out chan<- event, device linuxInput, marker *cursorPainter) error {
	write := device.write
	held := make(map[uint16]bool)
	releaseAll := func() error {
		for code := range held {
			if err := write(uiEvKey, code, 0); err != nil {
				return err
			}
			delete(held, code)
		}
		return write(uiEvSyn, uiSynReport, 0)
	}
	// XTest 与本地桌面共享按键状态，只释放本次远端实际按下的键。
	defer releaseAll()
	defer marker.hide()
	var enabled, touchpad bool
	var entry edge
	var pos, size point
	setPosition := func(next point) error {
		if err := device.moveTo(next, size); err != nil {
			return err
		}
		pos = next
		marker.show(pos, size)
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case e, ok := <-in:
			if !ok {
				return errors.New("输入通道已关闭")
			}
			switch e.Kind {
			case enter:
				marker.hide()
				touchpad = e.B == padMode
				if !touchpad {
					entry = edge(e.B).opposite()
					if !entry.valid() {
						return errors.New("无效屏幕方向")
					}
					size = device.desktop()
					if size.x < 1 || size.y < 1 {
						return errors.New("无法读取桌面尺寸")
					}
					start := entry.position(e.A, min(int32(8), size.x/2, size.y/2), size)
					if err := setPosition(start); err != nil {
						return err
					}
				}
				enabled = true
			case leave:
				marker.hide()
				enabled = false
				if err := releaseAll(); err != nil {
					return err
				}
			case motion:
				if !enabled {
					continue
				}
				// 逐条注入物理位移，保留悬停、拖动与折返轨迹。只有辅助箭头可以跳过过时的绘制请求。
				if !touchpad {
					pos = device.position(pos)
					dest := pos.add(point{clamp(e.A, -65536, 65536), clamp(e.B, -65536, 65536)})
					distance := entry.distance(dest, size)
					if len(held) == 0 && distance <= 0 && distance < entry.distance(pos, size) {
						enabled = false
						marker.hide()
						select {
						case out <- event{leave, entry.ratio(dest, size), 0}:
						case <-ctx.Done():
							return nil
						}
						continue
					}
					next := point{clamp(dest.x, 0, size.x), clamp(dest.y, 0, size.y)}
					if err := setPosition(next); err != nil {
						return err
					}
					continue
				}
				if err := write(uiEvRel, uiRelX, e.A); err != nil {
					return err
				}
				if err := write(uiEvRel, uiRelY, e.B); err != nil {
					return err
				}
				if err := write(uiEvSyn, uiSynReport, 0); err != nil {
					return err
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
					case 2048, 4096:
						axis := uint16(uiRelWheel)
						if e.A == 4096 {
							axis = uiRelHWheel
						}
						delta := e.B / 120
						if delta == 0 {
							delta = e.B
						}
						if err := write(uiEvRel, axis, delta); err != nil {
							return err
						}
						if err := write(uiEvSyn, uiSynReport, 0); err != nil {
							return err
						}
						continue
					default:
						continue
					}
				}
				if up, paired := releaseFor(e); paired && up == e {
					value = 0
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
				shifted = shifted && !held[42]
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

func (f virtualInput) write(typ, code uint16, value int32) error {
	now := time.Now()
	e := inputEventLinux{Sec: now.Unix(), Usec: int64(now.Nanosecond() / 1000), Type: typ, Code: code, Value: value}
	return binary.Write(f, binary.LittleEndian, &e)
}
