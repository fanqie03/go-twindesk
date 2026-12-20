#!/bin/sh
# 为 TwinDesk 接收端配置专用 uinput 组。仅写虚拟设备权限，不开放 /dev/input
# 物理键盘读取权限；这避免普通应用获得记录本机按键的能力。
set -eu

if [ "$(id -u)" -ne 0 ]; then
  echo "请用 sudo 运行：sudo $0 [登录用户名]" >&2
  exit 1
fi

target_user=${1:-${SUDO_USER:-}}
if [ -z "$target_user" ] || ! id "$target_user" >/dev/null 2>&1; then
  echo "未能确定桌面登录用户，请显式传入用户名。" >&2
  exit 1
fi

groupadd --system uinput 2>/dev/null || true
modprobe uinput
printf '%s\n' uinput > /etc/modules-load.d/twindesk-uinput.conf
printf '%s\n' 'KERNEL=="uinput", GROUP="uinput", MODE="0660"' > /etc/udev/rules.d/70-twindesk-uinput.rules
usermod -aG uinput "$target_user"
udevadm control --reload-rules
udevadm trigger --sysname-match=uinput
if [ -c /dev/uinput ]; then
  chgrp uinput /dev/uinput
  chmod 0660 /dev/uinput
fi

echo "已允许 $target_user 使用 TwinDesk 的 uinput 接收端。请注销并重新登录后启动 TwinDesk。"
