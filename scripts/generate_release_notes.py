#!/usr/bin/env python3
"""从 CHANGELOG.md 与 Git 提交记录中自动提取版本升级公告。"""

from __future__ import annotations

import argparse
import datetime
import json
import re
import subprocess
from pathlib import Path
from typing import Dict, List, Optional, Tuple

SECTION_RE = re.compile(r"^##\s+\[?v?(\d+\.\d+\.\d+(?:[-+][^\s\]]+)?)\]?(?:\s*\(([^)]+)\))?\s*$")
TAG_PREFIX_RE = re.compile(r"^(feat|fix|perf|refactor|docs|style|chore|build|ci)(?:\([^)]*\))?:\s*", re.I)
RELEASE_PREFIX_RE = re.compile(r"^Release\s+v?\d+\.\d+\.\d+[:：]?\s*", re.I)


def normalize_ver(raw: str) -> str:
    return raw.strip().lstrip("vV")


def parse_changelog(changelog_path: Path) -> List[Dict[str, str]]:
    if not changelog_path.is_file():
        return []

    text = changelog_path.read_text(encoding="utf-8")
    entries: List[Dict[str, str]] = []
    current_ver: Optional[str] = None
    current_date = ""
    buf: List[str] = []

    def flush() -> None:
        nonlocal current_ver, current_date, buf
        if current_ver is None:
            return
        body_lines = list(buf)
        while body_lines and (not body_lines[0].strip() or body_lines[0].strip() == "---"):
            body_lines.pop(0)
        while body_lines and (not body_lines[-1].strip() or body_lines[-1].strip() == "---"):
            body_lines.pop()
        notes = "\n".join(body_lines).strip()
        if notes:
            entries.append({
                "version": current_ver,
                "date": current_date,
                "notes": notes,
            })
        current_ver = None
        current_date = ""
        buf = []

    for line in text.splitlines():
        m = SECTION_RE.match(line.strip())
        if m:
            flush()
            current_ver = normalize_ver(m.group(1))
            current_date = (m.group(2) or "").strip()
            continue
        if current_ver is not None:
            buf.append(line)

    flush()
    return entries


def run_git(args: List[str], cwd: Path) -> str:
    try:
        proc = subprocess.run(
            ["git", *args],
            cwd=str(cwd),
            capture_output=True,
            text=True,
            check=False,
        )
        if proc.returncode == 0:
            return proc.stdout.strip()
    except OSError:
        pass
    return ""


def find_previous_tag(tag: str, repo_dir: Path) -> str:
    raw = run_git(["tag", "--sort=-v:refname"], repo_dir)
    if not raw:
        return ""
    tags = [t.strip() for t in raw.splitlines() if t.strip()]
    target_norm = normalize_ver(tag)
    for idx, t in enumerate(tags):
        if t == tag or normalize_ver(t) == target_norm:
            return tags[idx + 1] if idx + 1 < len(tags) else ""
    return tags[0] if tags else ""


def clean_commit_subject(subject: str) -> Tuple[str, str]:
    s = subject.strip()
    category = "其他调整"
    m = TAG_PREFIX_RE.match(s)
    if m:
        kind = m.group(1).lower()
        s = s[m.end():].strip()
        if kind == "feat":
            category = "新增功能"
        elif kind == "fix":
            category = "问题修复"
        elif kind in ("perf", "refactor"):
            category = "性能与优化"
    s = RELEASE_PREFIX_RE.sub("", s).strip()
    return category, s


def build_notes_from_git(tag: str, repo_dir: Path) -> str:
    prev_tag = find_previous_tag(tag, repo_dir)
    target_ref = tag if run_git(["rev-parse", "--verify", f"refs/tags/{tag}"], repo_dir) else "HEAD"
    rev_range = f"{prev_tag}..{target_ref}" if prev_tag else f"{target_ref}"
    log_args = ["log", rev_range, "--no-merges", "--pretty=format:%s"]
    if not prev_tag:
        log_args.extend(["-n", "12"])

    raw = run_git(log_args, repo_dir)
    if not raw:
        return f"### 版本更新\n- Multi-Server Monitor {tag} 版本发布与日常维护优化。"

    buckets: Dict[str, List[str]] = {
        "新增功能": [],
        "性能与优化": [],
        "问题修复": [],
        "其他调整": [],
    }
    seen = set()
    for line in raw.splitlines():
        subj = line.strip()
        if not subj or subj in seen:
            continue
        seen.add(subj)
        cat, cleaned = clean_commit_subject(subj)
        if cleaned:
            buckets[cat].append(cleaned)

    sections: List[str] = []
    for heading in ("新增功能", "性能与优化", "问题修复", "其他调整"):
        items = buckets[heading]
        if not items:
            continue
        bullets = "\n".join(f"- {item}" for item in items)
        sections.append(f"### {heading}\n{bullets}")

    return "\n\n".join(sections) if sections else f"### 版本更新\n- Multi-Server Monitor {tag} 发布更新。"


def main() -> None:
    parser = argparse.ArgumentParser(description="生成 Release 升级公告与历史版本清单")
    parser.add_argument("--tag", required=True, help="目标发布标签，例如 v1.8.8")
    parser.add_argument("--changelog", default="CHANGELOG.md", help="CHANGELOG.md 文件路径")
    parser.add_argument("--repo-dir", default=".", help="Git 仓库根目录")
    parser.add_argument("--limit", type=int, default=0, help="recentReleases 最大保留版本条数（<= 0 表示保留全部历史版本）")
    parser.add_argument("--out-notes", required=True, help="输出当前版本纯公告文本路径")
    parser.add_argument("--out-recent-json", required=True, help="输出 recentReleases JSON 路径")
    parser.add_argument("--out-github-body", default="", help="可选：输出完整 GitHub Release Markdown 说明路径")
    args = parser.parse_args()

    repo_dir = Path(args.repo_dir).resolve()
    changelog_path = Path(args.changelog)
    if not changelog_path.is_absolute():
        changelog_path = repo_dir / changelog_path

    target_ver = normalize_ver(args.tag)
    today = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%d")

    entries = parse_changelog(changelog_path)
    matched: Optional[Dict[str, str]] = None
    remaining: List[Dict[str, str]] = []
    for item in entries:
        if item["version"] == target_ver and matched is None:
            matched = item
        else:
            remaining.append(item)

    if matched is None:
        notes = build_notes_from_git(args.tag, repo_dir)
        matched = {
            "version": target_ver,
            "date": today,
            "notes": notes,
        }
    elif not matched.get("date"):
        matched["date"] = today

    all_releases = [matched, *remaining]
    recent = all_releases[: args.limit] if args.limit > 0 else all_releases

    out_notes_path = Path(args.out_notes)
    out_notes_path.parent.mkdir(parents=True, exist_ok=True)
    out_notes_path.write_text(matched["notes"] + "\n", encoding="utf-8")

    out_recent_path = Path(args.out_recent_json)
    out_recent_path.parent.mkdir(parents=True, exist_ok=True)
    out_recent_path.write_text(json.dumps(recent, ensure_ascii=False, indent=2), encoding="utf-8")

    if args.out_github_body:
        gh_body = (
            f"### 本次更新内容（v{target_ver}）\n\n"
            f"{matched['notes']}\n\n"
            "---\n\n"
            "### 下载说明\n"
            "- **macOS (Apple Silicon / Intel 通用版)**：下载 `Monitor-macos.dmg`，拖入「应用程序」即可使用。\n"
            "- **Windows (x64 图形安装向导 · 推荐)**：下载 **`Monitor-Setup-windows-amd64.exe`**，双击按向导完成安装，自动创建桌面快捷方式且全程无黑窗口。\n"
            "- **Windows (x64 绿色便携版)**：下载 `Monitor-windows-amd64.zip`，解压后双击其中的 `Monitor.exe` 即可打开原生图形界面。\n"
            "- **以下为应用内热更新专用内部文件（无需手动下载）**：`frontend-dist.tar.gz`、`manifest.json`、`monitor-core-*`。\n"
        )
        out_body_path = Path(args.out_github_body)
        out_body_path.parent.mkdir(parents=True, exist_ok=True)
        out_body_path.write_text(gh_body, encoding="utf-8")


if __name__ == "__main__":
    main()
