#!/usr/bin/env python3

import argparse
import json
from pathlib import Path
from typing import Dict, Iterable, Set


def read_jsonl(path: Path) -> Iterable[dict]:
    if not path.exists():
        return []
    out = []
    with path.open("r", encoding="utf-8") as fh:
        for line in fh:
            line = line.strip()
            if line:
                out.append(json.loads(line))
    return out


def load_discovered(path: Path) -> Dict[str, dict]:
    items: Dict[str, dict] = {}
    for row in read_jsonl(path):
        url = row.get("url")
        if url:
            items[url] = row
    return items


def load_url_set(path: Path) -> Set[str]:
    urls = set()
    for row in read_jsonl(path):
        url = row.get("url")
        if url:
            urls.add(url)
    return urls


def progress_bar(percent: float, width: int = 40) -> str:
    filled = max(0, min(width, int((percent / 100.0) * width)))
    return "█" * filled + "░" * (width - filled)


def format_num(value: int) -> str:
    return f"{value:,}"


def main() -> int:
    parser = argparse.ArgumentParser(description="Render preservation progress status.")
    parser.add_argument("--inventory-dir", default="inventory", help="Path to inventory directory")
    args = parser.parse_args()

    inventory_dir = Path(args.inventory_dir)
    discovered = load_discovered(inventory_dir / "discovered_urls.jsonl")
    archived = load_url_set(inventory_dir / "archived_urls.jsonl")
    failed = load_url_set(inventory_dir / "failed_urls.jsonl")
    excluded = load_url_set(inventory_dir / "excluded_urls.jsonl")

    total = len(discovered)
    archived_count = len(archived)
    failed_count = len(failed)
    excluded_count = len(excluded)
    pending_count = max(0, total - archived_count - failed_count - excluded_count)
    progress = (archived_count / total * 100.0) if total else 0.0

    print("── RPG Maker Forum Preservation - Status ─────────────────────")
    print(f"  Total URLs discovered : {format_num(total):>11}")
    print(f"  ✓ Archived            : {format_num(archived_count):>11}")
    print(f"  ⏳ Pending             : {format_num(pending_count):>11}")
    print(f"  ✗ Failed              : {format_num(failed_count):>11}")
    print(f"  ⊘ Excluded            : {format_num(excluded_count):>11}")
    print(f"  Progress              : [{progress_bar(progress)}] {progress:.1f}%")

    by_type_total: Dict[str, int] = {}
    by_type_archived: Dict[str, int] = {}
    for url, row in discovered.items():
        url_type = row.get("url_type", "unknown")
        by_type_total[url_type] = by_type_total.get(url_type, 0) + 1
        if url in archived:
            by_type_archived[url_type] = by_type_archived.get(url_type, 0) + 1

    print("\n  By type:")
    for key in sorted(by_type_total.keys()):
        done = by_type_archived.get(key, 0)
        total_t = by_type_total[key]
        print(f"    {key:<20}: {format_num(done):>7} / {format_num(total_t):>7} archived")
    print("──────────────────────────────────────────────────────────────")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
