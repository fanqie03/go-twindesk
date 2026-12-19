#!/usr/bin/env python3
"""把 docs/src 下的 Markdown 渲染成 docs 目录里的独立 HTML 页面。

站点托管只做静态文件分发（Cloudflare Pages / Jekyll 均按目录直出），
所以每个文档必须是已存在的 .html 文件；生成物随仓库提交，避免依赖
构建环境里的 Jekyll 插件与 permalink 规则，链接不会在线上回退到首页。
"""

from __future__ import annotations

import html
import re
import sys
from pathlib import Path

REPOSITORY_ROOT = Path(__file__).resolve().parents[1]
SOURCE_DIR = REPOSITORY_ROOT / "docs" / "src"
OUTPUT_DIR = REPOSITORY_ROOT / "docs"

# 与站点首页保持一致的深色版式，所有文档页共用。
LAYOUT = """<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="theme-color" content="#102a35"><title>{title} — Go TwinDesk</title><link rel="icon" href="assets/twindesk-mark.svg"><style>
*{{box-sizing:border-box}}body{{margin:0;background:#102a35;color:#f1f5f0;font:16px/1.8 Inter,"Segoe UI","Noto Sans SC",system-ui,sans-serif}}.bar,main,footer{{width:min(860px,calc(100% - 40px));margin:auto}}.bar{{height:76px;display:flex;align-items:center;justify-content:space-between;border-bottom:1px solid #33515a}}.brand{{display:flex;align-items:center;gap:10px;color:#f1f5f0;text-decoration:none;font-weight:700}}.brand img{{width:34px;height:34px}}.back{{color:#54dfb8;text-decoration:none;font-size:14px}}main{{padding:48px 0 70px}}h1{{font-size:clamp(34px,6vw,52px);line-height:1.2;letter-spacing:-.04em;margin:0 0 34px}}h2{{font-size:25px;margin:42px 0 12px;padding-top:18px;border-top:1px solid #33515a}}h3{{font-size:19px;margin:28px 0 8px}}p,li{{color:#c5d2cf}}a{{color:#65e0bd}}a:focus-visible{{outline:3px solid #d3ed83;outline-offset:3px}}blockquote{{margin:22px 0;padding:2px 18px;border-left:3px solid #54dfb8;background:#183944}}table{{border-collapse:collapse;display:block;overflow:auto}}th,td{{text-align:left;padding:10px 13px;border:1px solid #33515a}}th{{color:#d3ed83}}code{{color:#d3ed83}}pre{{overflow:auto;padding:16px;background:#091e26;border:1px solid #33515a;border-radius:5px}}pre code{{color:#f1f5f0}}footer{{padding:24px 0 40px;border-top:1px solid #33515a;color:#9db1af;font-size:13px}}footer a{{color:#f1f5f0}}@media(max-width:550px){{.bar{{height:64px}}main{{padding-top:34px}}h2{{font-size:22px}}}}
</style></head><body><header class="bar"><a class="brand" href="./"><img src="assets/twindesk-mark.svg" alt=""><span>Go TwinDesk</span></a><a class="back" href="./">返回项目首页</a></header><main>
<h1>{title}</h1>
{content}
</main><footer>Go TwinDesk · {version} · <a href="https://github.com/fanqie03/go-twindesk">GitHub 仓库</a></footer></body></html>
"""

CODE_SPAN = re.compile(r"`([^`]+)`")
LINK = re.compile(r"\[([^\]]+)\]\(([^)\s]+)\)")
BOLD = re.compile(r"\*\*([^*]+)\*\*")
TABLE_RULE = re.compile(r"^\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?$")
FENCE = re.compile(r"^\s*(```|~~~)")


def escape(text: str) -> str:
    return html.escape(text, quote=False)


def inline(text: str) -> str:
    """先切出行内代码，避免其中的 * 和 [ ] 被当作强调或链接。"""
    parts: list[str] = []
    for index, chunk in enumerate(CODE_SPAN.split(text)):
        if index % 2:
            parts.append(f"<code>{escape(chunk)}</code>")
            continue
        chunk = escape(chunk)
        chunk = BOLD.sub(r"<strong>\1</strong>", chunk)
        chunk = LINK.sub(r'<a href="\2">\1</a>', chunk)
        parts.append(chunk)
    return "".join(parts)


def table(rows: list[str]) -> str:
    cells = [[cell.strip() for cell in row.strip().strip("|").split("|")] for row in rows]
    head, body = cells[0], cells[1:]
    out = ["<table>", "<thead><tr>"]
    out += [f"<th>{inline(cell)}</th>" for cell in head]
    out.append("</tr></thead><tbody>")
    for row in body:
        out.append("<tr>" + "".join(f"<td>{inline(cell)}</td>" for cell in row) + "</tr>")
    out.append("</tbody></table>")
    return "\n".join(out)


def render(markdown: str) -> str:
    lines = markdown.splitlines()
    out: list[str] = []
    i = 0
    while i < len(lines):
        line = lines[i]
        stripped = line.strip()

        if not stripped:
            i += 1
            continue

        fence = FENCE.match(line)
        if fence:
            marker = fence.group(1)
            i += 1
            block: list[str] = []
            while i < len(lines) and not lines[i].strip().startswith(marker):
                block.append(lines[i])
                i += 1
            i += 1
            out.append("<pre><code>" + escape("\n".join(block)) + "</code></pre>")
            continue

        heading = re.match(r"^(#{1,6})\s+(.*)$", stripped)
        if heading:
            level = len(heading.group(1))
            out.append(f"<h{level}>{inline(heading.group(2).strip())}</h{level}>")
            i += 1
            continue

        if stripped.startswith(">"):
            block = []
            while i < len(lines) and lines[i].strip().startswith(">"):
                block.append(lines[i].strip().lstrip(">").strip())
                i += 1
            out.append("<blockquote><p>" + inline(" ".join(block)) + "</p></blockquote>")
            continue

        if "|" in stripped and i + 1 < len(lines) and TABLE_RULE.match(lines[i + 1].strip()):
            block = [stripped]
            i += 2  # 跳过表头下的分隔行
            while i < len(lines) and "|" in lines[i]:
                block.append(lines[i].strip())
                i += 1
            out.append(table(block))
            continue

        ordered = re.match(r"^\d+\.\s+", stripped)
        bullet = re.match(r"^[-*]\s+", stripped)
        if ordered or bullet:
            tag = "ol" if ordered else "ul"
            pattern = r"^\d+\.\s+" if ordered else r"^[-*]\s+"
            items: list[str] = []
            while i < len(lines):
                current = lines[i].strip()
                if re.match(pattern, current):
                    items.append(re.sub(pattern, "", current))
                elif current and items and not current.startswith(("#", ">", "|", "-", "*")):
                    items[-1] += " " + current  # 续行并入上一条
                else:
                    break
                i += 1
            out.append(f"<{tag}>" + "".join(f"<li>{inline(item)}</li>" for item in items) + f"</{tag}>")
            continue

        if stripped in {"---", "***"}:
            out.append("<hr>")
            i += 1
            continue

        block = [stripped]
        i += 1
        while i < len(lines):
            current = lines[i].strip()
            if not current or FENCE.match(lines[i]) or current.startswith(("#", ">", "-", "*", "|")) or re.match(r"^\d+\.\s", current):
                break
            block.append(current)
            i += 1
        out.append("<p>" + inline(" ".join(block)) + "</p>")

    return "\n".join(out)


def version() -> str:
    text = (REPOSITORY_ROOT / "mygo.json").read_text(encoding="utf-8")
    match = re.search(r'"version"\s*:\s*"([^"]+)"', text)
    return match.group(1) if match else "0.0.0"


def check_links() -> int:
    """站内链接必须指向真实存在的文件，否则线上会回退到首页。"""
    missing: list[str] = []
    for page in sorted(OUTPUT_DIR.glob("*.html")):
        text = page.read_text(encoding="utf-8")
        for href in re.findall(r'href="([^"]+)"', text):
            if href.startswith(("http://", "https://", "#", "mailto:")):
                continue
            target = (page.parent / href.split("#")[0]).resolve()
            if not target.exists():
                missing.append(f"{page.name} -> {href}")
    if missing:
        print("存在无法跳转的站内链接：", file=sys.stderr)
        for item in missing:
            print("  " + item, file=sys.stderr)
        return 1
    print("站内链接全部可达。")
    return 0


def main() -> int:
    if not SOURCE_DIR.is_dir():
        print(f"找不到 Markdown 源目录：{SOURCE_DIR}", file=sys.stderr)
        return 1
    release = version()
    built = 0
    for source in sorted(SOURCE_DIR.glob("*.md")):
        markdown = source.read_text(encoding="utf-8")
        title = source.stem
        first = re.match(r"^#\s+(.+)$", markdown, re.MULTILINE)
        if first:
            title = first.group(1).strip()
            markdown = markdown[first.end():]
        page = LAYOUT.format(title=escape(title), content=render(markdown), version=release)
        destination = OUTPUT_DIR / f"{source.stem}.html"
        destination.write_text(page, encoding="utf-8")
        built += 1
        print(f"{source.name} → {destination.relative_to(REPOSITORY_ROOT)}")
    print(f"共生成 {built} 个文档页面。")
    return check_links()


if __name__ == "__main__":
    raise SystemExit(main())
