#!/usr/bin/env python3
"""汇总 Go TwinDesk 的 Windows 与 Android 产物。

Windows 在本机构建，Android 交给 GitHub Actions 的 Build packages 工作流，
最后统一生成 SHA256SUMS.txt。仓库不再提供 macOS 与 iOS 目标。
"""

from __future__ import annotations

import argparse
import hashlib
import json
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
BUILD_WORKFLOW = ".github/workflows/build.yml"
ANDROID_ARTIFACT = "android"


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

    repository = repository.replace(".git", "")
    if len(repository.split("/")) != 2:
        raise RuntimeError(f"无法从 origin 解析 GitHub 仓库：{remote}")
    return repository


def require_clean_worktree() -> str:
    if run(["git", "status", "--porcelain"], capture=True):
        raise RuntimeError(
            "工作区有未提交改动。请先提交并推送，再运行全平台构建，"
            "确保本地 Windows 产物与 GitHub Android 产物使用同一份源码。"
        )
    return run(["git", "rev-parse", "HEAD"], capture=True)


def build_windows(scratch: Path, output: Path) -> None:
    """用 mygo build 出带图标、清单和版本信息的 exe；裸 go build 不带 PE 资源。

    x64 与 arm64 各出一份压缩包，仅用于手动下载；带 MYGO_UPDATER_PRIVATE_KEY
    构建时 mygo 还会额外签名并产出更新归档与 update-windows-<架构>.json。
    """
    for platform, arch in (("windows/amd64", "x64"), ("windows/arm64", "arm64")):
        stage = scratch / f"windows-{arch}"
        run(
            [
                "mygo",
                "build",
                "-platform",
                platform,
                "--skip-installer",
                "-o",
                str(stage),
            ]
        )
        built = stage / f"windows-{arch}" / "go-twindesk.exe"
        if not built.is_file():
            raise RuntimeError(f"找不到 Windows {arch} 构建产物：{built}")
        executable = scratch / f"TwinDesk-{arch}.exe"
        shutil.copy2(built, executable)
        with zipfile.ZipFile(
            output / f"TwinDesk-windows-{arch}.zip", "w", zipfile.ZIP_DEFLATED
        ) as archive:
            # 压缩包内固定叫 TwinDesk.exe，方便手动下载后直接运行；签名更新走 mygo 生成的 tar.gz 归档。
            archive.write(executable, "TwinDesk.exe")


def trigger_build(repository: str, ref: str) -> int:
    run(["gh", "auth", "status", "--hostname", "github.com"])
    started_at = datetime.now(timezone.utc).timestamp()
    run(["gh", "workflow", "run", BUILD_WORKFLOW, "--repo", repository, "--ref", ref])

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
                    BUILD_WORKFLOW,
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
    raise RuntimeError("两分钟内没有找到刚触发的构建记录。")


def wait_for_build(repository: str, run_id: int, timeout_minutes: int, local_commit: str) -> None:
    run_url = f"https://github.com/{repository}/actions/runs/{run_id}"
    deadline = time.monotonic() + timeout_minutes * 60
    while time.monotonic() < deadline:
        status = json.loads(
            run(
                ["gh", "run", "view", str(run_id), "--repo", repository, "--json", "status,conclusion,headSha"],
                capture=True,
            )
        )
        print(f"构建状态：{status['status']}", flush=True)
        if status["status"] == "completed":
            if status["conclusion"] != "success":
                raise RuntimeError(f"构建结果为 {status['conclusion']}。运行记录：{run_url}")
            if status["headSha"] != local_commit:
                raise RuntimeError(
                    f"GitHub 构建使用 {status['headSha']}，本地 Windows 产物使用 {local_commit}。"
                    f"请确认 --ref 指向当前已推送提交后重试。运行记录：{run_url}"
                )
            return
        time.sleep(10)
    raise RuntimeError(f"构建超过 {timeout_minutes} 分钟仍未完成。运行记录：{run_url}")


def download_android(repository: str, run_id: int, scratch: Path, output: Path) -> None:
    destination = scratch / "android"
    destination.mkdir(parents=True)
    run(
        [
            "gh",
            "run",
            "download",
            str(run_id),
            "--repo",
            repository,
            "--name",
            ANDROID_ARTIFACT,
            "--dir",
            str(destination),
        ]
    )
    for apk in destination.glob("*.apk"):
        shutil.copy2(apk, output / apk.name)


def write_checksums(output: Path) -> None:
    lines = []
    for asset in sorted(output.iterdir()):
        if asset.is_file() and asset.name != "SHA256SUMS.txt":
            digest = hashlib.sha256(asset.read_bytes()).hexdigest()
            lines.append(f"{digest}  {asset.name}")
    (output / "SHA256SUMS.txt").write_text("\n".join(lines) + "\n", encoding="ascii")


def main() -> int:
    parser = argparse.ArgumentParser(description="构建 Go TwinDesk 的 Windows 与 Android 版本")
    parser.add_argument("--ref", help="已推送到 GitHub 的分支或标签，默认当前分支")
    parser.add_argument("--output-directory", default="dist/rebuild-all", help="产物目录，默认 dist/rebuild-all")
    parser.add_argument("--build-timeout-minutes", type=int, default=40, help="工作流超时分钟数")
    args = parser.parse_args()

    scratch: Path | None = None
    try:
        for command in ("go", "mygo", "git", "gh"):
            if shutil.which(command) is None:
                raise RuntimeError(f"找不到 {command} 命令，请先安装并配置对应工具。")
        if args.build_timeout_minutes <= 0:
            raise RuntimeError("--build-timeout-minutes 必须大于 0。")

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

        print(f"构建 Windows 产物。仓库 {repository}，提交 {local_commit}", flush=True)
        build_windows(scratch, output)

        print(f"触发 GitHub Android 构建。引用 {ref}", flush=True)
        run_id = trigger_build(repository, ref)
        print(f"等待构建完成，运行编号 {run_id}。", flush=True)
        wait_for_build(repository, run_id, args.build_timeout_minutes, local_commit)
        download_android(repository, run_id, scratch, output)
        write_checksums(output)

        print(f"\n全部版本构建完成，产物目录：{output}")
        for asset in sorted(output.iterdir()):
            if asset.is_file():
                print(f"{asset.name:34} {asset.stat().st_size:>12,} bytes")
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
