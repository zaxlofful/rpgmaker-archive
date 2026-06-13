#!/usr/bin/env python3

import argparse
import hashlib
import json
import logging
import os
import time
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path
from typing import Dict, Iterable, List, Optional, Set, Tuple
from urllib.parse import urlparse, urlunparse

try:
    import waybackpy
except ImportError:
    class _WaybackPyFallback:
        class Url:  # pragma: no cover
            def __init__(self, *_args, **_kwargs):
                raise ImportError("waybackpy is required for submission runs")

    waybackpy = _WaybackPyFallback()

FORUM_HOST = "forums.rpgmakerweb.com"
USER_AGENT = (
    "RPGMakerForumPreservation/1.0 "
    "(community archiving before Dec-2026 closure; +https://web.archive.org)"
)


@dataclass
class SubmitResult:
    url: str
    archive_url: str
    archive_timestamp: str
    already_present: bool


def now_iso() -> str:
    return datetime.now(tz=timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def normalize_url(raw_url: str) -> Optional[str]:
    raw_url = (raw_url or "").strip()
    if not raw_url:
        return None

    parsed = urlparse(raw_url)
    if parsed.netloc.lower() != FORUM_HOST:
        return None

    path = parsed.path or "/"
    if path != "/" and not path.endswith("/") and "/page-" not in path:
        path = path + "/"

    return urlunparse(("https", FORUM_HOST, path, "", "", ""))


def read_jsonl(path: Path) -> List[dict]:
    if not path.exists():
        return []
    rows = []
    with path.open("r", encoding="utf-8") as fh:
        for line in fh:
            line = line.strip()
            if not line:
                continue
            rows.append(json.loads(line))
    return rows


def append_jsonl(path: Path, payload: dict) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("a", encoding="utf-8") as fh:
        fh.write(json.dumps(payload, separators=(",", ":"), ensure_ascii=True))
        fh.write("\n")
        fh.flush()
        os.fsync(fh.fileno())


def load_discovered_map(path: Path) -> Dict[str, dict]:
    discovered = {}
    for row in read_jsonl(path):
        url = normalize_url(row.get("url", ""))
        if not url:
            continue
        row["url"] = url
        discovered[url] = row
    return discovered


def load_url_set(path: Path) -> Set[str]:
    out: Set[str] = set()
    for row in read_jsonl(path):
        url = normalize_url(row.get("url", ""))
        if url:
            out.add(url)
    return out


def compute_pending_urls(
    discovered: Dict[str, dict],
    archived: Set[str],
    failed: Set[str],
    excluded: Set[str],
) -> List[str]:
    pending = []
    for url in discovered:
        if url in archived or url in failed or url in excluded:
            continue
        pending.append(url)
    return sorted(pending)


def shard_assignment(url: str, shard_count: int) -> int:
    digest = hashlib.sha256(url.encode("utf-8")).digest()
    value = int.from_bytes(digest[:8], byteorder="big", signed=False)
    return value % shard_count


def in_shard(url: str, shard_count: Optional[int], shard_index: Optional[int]) -> bool:
    if shard_count is None or shard_index is None:
        return True
    return shard_assignment(url, shard_count) == shard_index


def update_discovered_status(discovered_path: Path, target_url: str, status: str) -> None:
    rows = read_jsonl(discovered_path)
    changed = False
    for row in rows:
        url = normalize_url(row.get("url", ""))
        if url == target_url:
            if row.get("status") != status:
                row["status"] = status
                changed = True
    if not changed:
        return

    temp = discovered_path.with_suffix(discovered_path.suffix + ".tmp")
    with temp.open("w", encoding="utf-8") as fh:
        for row in rows:
            fh.write(json.dumps(row, separators=(",", ":"), ensure_ascii=True))
            fh.write("\n")
        fh.flush()
        os.fsync(fh.fileno())
    os.replace(temp, discovered_path)


def _extract_archive_metadata(result_obj, url: str) -> Tuple[str, str]:
    archive_url = getattr(result_obj, "archive_url", "") or ""
    timestamp = str(getattr(result_obj, "timestamp", "") or "")
    if not archive_url:
        archive_url = f"https://web.archive.org/web/{timestamp}/{url}" if timestamp else ""
    if not timestamp and archive_url:
        parts = archive_url.split("/web/")
        if len(parts) > 1:
            timestamp = parts[1].split("/")[0]
    return archive_url, timestamp


def submit_or_detect_existing(url: str, ia_key: Optional[str]) -> SubmitResult:
    target = waybackpy.Url(url, USER_AGENT, ia_key)
    try:
        existing = target.newest()
        archive_url, archive_timestamp = _extract_archive_metadata(existing, url)
        return SubmitResult(
            url=url,
            archive_url=archive_url,
            archive_timestamp=archive_timestamp,
            already_present=True,
        )
    except Exception:
        pass

    saved = target.save()
    archive_url, archive_timestamp = _extract_archive_metadata(saved, url)
    return SubmitResult(
        url=url,
        archive_url=archive_url,
        archive_timestamp=archive_timestamp,
        already_present=False,
    )


def is_rate_limited(exc: Exception) -> bool:
    msg = str(exc).lower()
    return "429" in msg or "too many requests" in msg or "rate limit" in msg


def rate_limit_sleep_seconds(exc: Exception) -> float:
    retry_after = getattr(exc, "retry_after", None)
    if retry_after is not None:
        try:
            value = float(retry_after)
            if value > 0:
                return value
        except (TypeError, ValueError):
            pass
    response = getattr(exc, "response", None)
    if response is not None:
        headers = getattr(response, "headers", {}) or {}
        value = headers.get("Retry-After") or headers.get("retry-after")
        if value:
            try:
                parsed = float(value)
                if parsed > 0:
                    return parsed
            except ValueError:
                pass
    return 120.0


def parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(description="Submit pending forum URLs to the Wayback Machine.")
    p.add_argument("--inventory-dir", default="inventory", help="Path to inventory directory")
    p.add_argument("--ia-key", default=None, help="Internet Archive key")
    p.add_argument("--max-runtime-minutes", type=int, default=335, help="Maximum runtime")
    p.add_argument("--rate-seconds", type=float, default=None, help="Seconds between submissions")
    p.add_argument("--max-attempts", type=int, default=3, help="Max attempts per URL")
    p.add_argument("--shard-count", type=int, default=None, help="Deterministic shard count")
    p.add_argument("--shard-index", type=int, default=None, help="Shard index to process")
    p.add_argument("--log-level", default="info", help="debug | info | warn | error")
    return p.parse_args()


def main() -> int:
    args = parse_args()

    logging.basicConfig(
        level=getattr(logging, args.log_level.upper(), logging.INFO),
        format="%(asctime)s %(levelname)s %(message)s",
    )

    inventory_dir = Path(args.inventory_dir)
    discovered_path = inventory_dir / "discovered_urls.jsonl"
    archived_path = inventory_dir / "archived_urls.jsonl"
    failed_path = inventory_dir / "failed_urls.jsonl"
    excluded_path = inventory_dir / "excluded_urls.jsonl"

    ia_key = args.ia_key or os.getenv("IA_KEY")
    if args.rate_seconds is None:
        rate_seconds = 0.35 if ia_key else 2.5
    else:
        rate_seconds = args.rate_seconds

    if (args.shard_count is None) != (args.shard_index is None):
        raise SystemExit("--shard-count and --shard-index must be provided together")
    if args.shard_count is not None:
        if args.shard_count <= 0:
            raise SystemExit("--shard-count must be > 0")
        if args.shard_index < 0 or args.shard_index >= args.shard_count:
            raise SystemExit("--shard-index must be in [0, shard-count)")

    discovered = load_discovered_map(discovered_path)
    archived = load_url_set(archived_path)
    failed = load_url_set(failed_path)
    excluded = load_url_set(excluded_path)
    pending = compute_pending_urls(discovered, archived, failed, excluded)

    deadline = time.monotonic() + (args.max_runtime_minutes * 60)
    processed = 0

    for url in pending:
        if time.monotonic() >= deadline - 5:
            logging.info("Stopping cleanly near runtime limit after %d URLs", processed)
            break
        if not in_shard(url, args.shard_count, args.shard_index):
            continue

        success = False
        for attempt in range(1, args.max_attempts + 1):
            try:
                result = submit_or_detect_existing(url, ia_key)
                append_jsonl(
                    archived_path,
                    {
                        "url": result.url,
                        "archive_url": result.archive_url,
                        "archive_timestamp": result.archive_timestamp,
                        "archived_at": now_iso(),
                        "method": "waybackpy",
                        "already_present": result.already_present,
                    },
                )
                update_discovered_status(discovered_path, url, "archived")
                success = True
                processed += 1
                time.sleep(rate_seconds)
                break
            except Exception as exc:
                logging.warning("Attempt %d failed for %s: %s", attempt, url, exc)
                if is_rate_limited(exc):
                    time.sleep(rate_limit_sleep_seconds(exc))
                elif attempt < args.max_attempts:
                    time.sleep(min(10 * attempt, 30))
                if attempt == args.max_attempts:
                    append_jsonl(
                        failed_path,
                        {
                            "url": url,
                            "attempts": args.max_attempts,
                            "last_error": str(exc),
                            "failed_at": now_iso(),
                        },
                    )
                    update_discovered_status(discovered_path, url, "failed")

        if not success:
            processed += 1

    logging.info("Submission run complete")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
