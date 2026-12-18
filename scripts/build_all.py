#!/usr/bin/env python3
"""构建 Go TwinDesk 桌面、Android 和 iOS 版本。"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
import zipfile
from datetime import datetime, timezone
from pathlib import Path
from urllib.parse import urlparse


REPOSITORY_ROOT = Path(__file__).resolve().parents[1]
MOBILE_WORKFLOW = ".github/workflows/mobile.yml"
ARTIFACT_NAMES = ("android-arm64", "android-arm", "ios-unsigned")


def run(command: list[str], *, cwd: Path = REPOSITORY_ROOT, capture: bool = False) -> str:
    """执行外部命令并将失败转换成带命令行的错误。"""
    result = subprocess.run(
        command,
        cwd=cwd,
        text=True,
        encoding="utf-8",
        errors="replace",
        check=False,
        stdout=subprocess.PIPE if capture else None,
    )
    if result.returncode != 0:
        raise RuntimeError(f"命令失败（{result.returncode}）：{' '.join(command)}")
    return result.stdout.strip() if capture else ""


def find_repository() -> str:
    remote = run(["git", "remote", "get-url", "origin"], capture=True)
    if remote.startswith("git@github.com:"):
        repository = remote.removeprefix("git@github.com:")
    else:
        parsed = urlparse(remote)
        if parsed.hostname != "github.com":
            raise RuntimeError(f"origin 不是 GitHub 仓库地址：{remote}")
        repository = parsed.path.lstrip("/")

    repository = re.sub(r"\.git$", "", repository)
    if len(repository.split("/")) != 2:
        raise RuntimeError(f"无法从 origin 解析 GitHub 仓库：{remote}")
    return repository


def require_clean_worktree() -> str:
    if run(["git", "status", "--porcelain"], capture=True):
        raise RuntimeError(
            "工作区有未提交改动。请先提交并推送，再运行全平台构建，"
            "确保桌面端与 GitHub 移动端使用同一份源码。"
        )
    return run(["git", "rev-parse", "HEAD"], capture=True)


def build_desktop(scratch: Path, output: Path) -> None:
    mygo_version = run(
        ["go", "list", "-m", "-f", "{{.Version}}", "github.com/egoist/mygo"],
        capture=True,
    )
    print(f"使用 go.mod 锁定的 MyGo 版本 {mygo_version} 构建桌面端。", flush=True)
    run(["go", "install", f"github.com/egoist/mygo/cmd/mygo@{mygo_version}"])

    go_path = run(["go", "env", "GOPATH"], capture=True)
    go_bin = Path(go_path) / "bin"
    os.environ["PATH"] = str(go_bin) + os.pathsep + os.environ.get("PATH", "")
    mygo = go_bin / ("mygo.exe" if os.name == "nt" else "mygo")
    if not mygo.is_file():
        raise RuntimeError(f"MyGo 安装完成，但找不到命令：{mygo}")

    targets = (
        ("windows/amd64", scratch / "windows", ["-skip-installer"]),
        ("darwin/arm64", scratch / "macos-arm64", ["-skip-dmg"]),
        ("darwin/amd64", scratch / "macos-amd64", ["-skip-dmg"]),
    )
    for platform, destination, flags in targets:
        run([str(mygo), "build", "-platform", platform, *flags, "-o", str(destination)], cwd=REPOSITORY_ROOT)

    windows_executable = scratch / "windows" / "windows-amd64" / "go-twindesk.exe"
    if not windows_executable.is_file():
        raise RuntimeError(f"找不到 Windows 构建产物：{windows_executable}")
    shutil.copy2(windows_executable, output / "TwinDesk-windows-x64.exe")
    with zipfile.ZipFile(output / "TwinDesk-windows-x64.zip", "w", zipfile.ZIP_DEFLATED) as archive:
        archive.write(output / "TwinDesk-windows-x64.exe", "TwinDesk-windows-x64.exe")

    for architecture in ("arm64", "amd64"):
        app = scratch / f"macos-{architecture}" / f"darwin-{architecture}" / "go-twindesk.app"
        if not app.is_dir():
            raise RuntimeError(f"找不到 macOS 构建产物：{app}")
        app_name = f"TwinDesk-macOS-{architecture}.app"
        final_app = output / app_name
        if final_app.exists():
            shutil.rmtree(final_app)
        shutil.copytree(app, final_app)
        archive_path = output / f"TwinDesk-macOS-{architecture}.zip"
        with zipfile.ZipFile(archive_path, "w", zipfile.ZIP_DEFLATED) as archive:
            # 保留 .app 顶层目录，解压后可直接拖到 Applications。
            for file_path in final_app.rglob("*"):
                if file_path.is_file():
                    archive.write(file_path, file_path.relative_to(output).as_posix())


def trigger_mobile_build(repository: str, ref: str) -> int:
    run(["gh", "auth", "status", "--hostname", "github.com"])
    started_at = datetime.now(timezone.utc).timestamp()
    run(["gh", "workflow", "run", MOBILE_WORKFLOW, "--repo", repository, "--ref", ref])

    # gh workflow run 不返回 run ID，因此按触发时间找回本次工作流的运行记录。
    deadline = time.monotonic() + 120
    while time.monotonic() < deadline:
        runs = json.loads(
            run(
                [
                    "gh",
                    "run",
                    "list",
                    "--repo",
                    repository,
                    "--workflow",
                    MOBILE_WORKFLOW,
                    "--branch",
                    ref,
                    "--event",
                    "workflow_dispatch",
                    "--limit",
                    "10",
                    "--json",
                    "databaseId,createdAt",
                ],
                capture=True,
            )
        )
        for item in runs:
            created_at = datetime.fromisoformat(item["createdAt"].replace("Z", "+00:00"))
            if created_at.timestamp() >= started_at - 5:
                return int(item["databaseId"])
        time.sleep(3)
    raise RuntimeError("两分钟内没有找到刚触发的移动端构建记录。")


def wait_for_mobile_build(repository: str, run_id: int, timeout_minutes: int, local_commit: str) -> None:
    run_url = f"https://github.com/{repository}/actions/runs/{run_id}"
    deadline = time.monotonic() + timeout_minutes * 60
    while time.monotonic() < deadline:
        status = json.loads(
            run(
                ["gh", "run", "view", str(run_id), "--repo", repository, "--json", "status,conclusion,headSha"],
                capture=True,
            )
        )
        print(f"移动端构建状态：{status['status']}", flush=True)
        if status["status"] == "completed":
            if status["conclusion"] != "success":
                raise RuntimeError(f"移动端构建结果为 {status['conclusion']}。运行记录：{run_url}")
            if status["headSha"] != local_commit:
                raise RuntimeError(
                    f"GitHub 移动端构建使用 {status['headSha']}，本地桌面端使用 {local_commit}。"
                    f"请确认 --ref 指向当前已推送提交后重试。运行记录：{run_url}"
                )
            return
        time.sleep(10)
    raise RuntimeError(f"移动端构建超过 {timeout_minutes} 分钟仍未完成。运行记录：{run_url}")


def download_mobile_build(repository: str, run_id: int, scratch: Path, output: Path) -> None:
    mobile = scratch / "mobile"
    mobile.mkdir(parents=True)
    for artifact_name in ARTIFACT_NAMES:
        destination = mobile / artifact_name
        destination.mkdir()
        run(
            [
                "gh",
                "run",
                "download",
                str(run_id),
                "--repo",
                repository,
                "--name",
                artifact_name,
                "--dir",
                str(destination),
            ]
        )

    artifacts = (
        ("android-arm64/android", "go-twindesk-*.apk", "TwinDesk-android-arm64.apk"),
        ("android-arm/android", "go-twindesk-*.apk", "TwinDesk-android-armv7.apk"),
        ("ios-unsigned/ios-arm64", "go-twindesk-*.ipa", "TwinDesk-ios-unsigned.ipa"),
        ("ios-unsigned", "simulator.zip", "TwinDesk-ios-simulator.zip"),
    )
    for directory, pattern, output_name in artifacts:
        matches = list((mobile / directory).glob(pattern))
        if len(matches) != 1:
            raise RuntimeError(f"预期找到一个 {directory}/{pattern}，实际找到 {len(matches)} 个。")
        shutil.copy2(matches[0], output / output_name)


def write_checksums(output: Path) -> None:
    lines = []
    for asset in sorted(output.iterdir()):
        if asset.is_file() and asset.name != "SHA256SUMS.txt":
            digest = hashlib.sha256(asset.read_bytes()).hexdigest()
            lines.append(f"{digest}  {asset.name}")
    (output / "SHA256SUMS.txt").write_text("\n".join(lines) + "\n", encoding="ascii")


def main() -> int:
    parser = argparse.ArgumentParser(description="构建 Go TwinDesk 所有桌面和移动平台版本")
    parser.add_argument("--ref", help="已推送到 GitHub 的分支或标签，默认当前分支")
    parser.add_argument("--output-directory", default="dist/rebuild-all", help="产物目录，默认 dist/rebuild-all")
    parser.add_argument("--mobile-timeout-minutes", type=int, default=25, help="移动端工作流超时分钟数")
    args = parser.parse_args()

    scratch: Path | None = None
    try:
        for command in ("go", "git", "gh"):
            if shutil.which(command) is None:
                raise RuntimeError(f"找不到 {command} 命令，请先安装并配置对应工具。")
        if args.mobile_timeout_minutes <= 0:
            raise RuntimeError("--mobile-timeout-minutes 必须大于 0。")

        ref = args.ref or run(["git", "branch", "--show-current"], capture=True)
        if not ref:
            raise RuntimeError("无法确定 Git 分支，请通过 --ref 指定已推送的分支或标签。")
        local_commit = require_clean_worktree()
        repository = find_repository()
        output = Path(args.output_directory)
        if not output.is_absolute():
            output = REPOSITORY_ROOT / output
        output.mkdir(parents=True, exist_ok=True)

        scratch_root = REPOSITORY_ROOT / "dist"
        scratch_root.mkdir(parents=True, exist_ok=True)
        scratch = Path(tempfile.mkdtemp(prefix=".build-all-", dir=scratch_root))
        print(f"构建桌面端。仓库 {repository}，提交 {local_commit}", flush=True)
        build_desktop(scratch, output)

        print(f"触发 GitHub 移动端构建。引用 {ref}", flush=True)
        run_id = trigger_mobile_build(repository, ref)
        print(f"等待移动端构建完成，运行编号 {run_id}。", flush=True)
        wait_for_mobile_build(repository, run_id, args.mobile_timeout_minutes, local_commit)
        download_mobile_build(repository, run_id, scratch, output)
        write_checksums(output)

        print(f"\n全部版本构建完成，产物目录：{output}")
        for asset in sorted(output.iterdir()):
            if asset.is_file():
                print(f"{asset.name:36} {asset.stat().st_size:>12,} bytes")
        print(f"GitHub Actions 运行记录：https://github.com/{repository}/actions/runs/{run_id}")
        return 0
    except (OSError, RuntimeError, json.JSONDecodeError) as error:
        print(f"构建失败：{error}", file=sys.stderr)
        return 1
    finally:
        if scratch is not None:
            shutil.rmtree(scratch, ignore_errors=True)


if __name__ == "__main__":
    raise SystemExit(main())
