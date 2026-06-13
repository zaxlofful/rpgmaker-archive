# rpgmaker-archive

Community-driven preservation platform for the official RPG Maker forum at https://forums.rpgmakerweb.com. This repository is designed for long-running, auditable archival operations with two fully separate systems: Go-based discovery that builds a canonical URL inventory, and Python-based submission that sends pending URLs to the Wayback Machine through WaybackPy.

## Urgency

The forum becomes read-only on 2026-06-18 and permanently shuts down on 2026-12-11. There is no official archive, so this repository exists to preserve community knowledge before content disappears.

## Why JSONL Inventory (And Why No SQLite)

- Durable state is stored in Git-trackable JSON and JSONL files under inventory/.
- The inventory itself is a preservation artifact that can be forked, reviewed, diffed, and resumed from plain Git history.
- SQLite and other binary stores are intentionally not used to keep state transparent, portable, and easy for distributed contributors.

## Architecture

```mermaid
flowchart LR
		A[Go Discovery System\ncmd/crawler] --> B[inventory/discovered_urls.jsonl]
		A --> C[inventory/crawl_checkpoints.json]
		D[Python Submission System\nscripts/submit.py] --> E[inventory/archived_urls.jsonl]
		D --> F[inventory/failed_urls.jsonl]
		D --> G[inventory/excluded_urls.jsonl]
		B --> D
		E --> H[scripts/status.py]
		F --> H
		G --> H
```

Discovery never submits to IA. Submission never crawls the forum.

## Repository Layout

See:

- cmd/crawler/main.go
- internal/crawler/
- internal/inventory/
- internal/report/report.go
- scripts/submit.py
- scripts/status.py
- .github/workflows/crawl.yml
- .github/workflows/archive.yml

## Local Crawl (Go)

1. Install Go 1.22+.
2. Run:

```bash
go run ./cmd/crawler crawl \
	--inventory-dir inventory \
	--crawl-rate 2.0 \
	--max-runtime-minutes 335
```

Status command:

```bash
go run ./cmd/crawler status --inventory-dir inventory
```

## Local Submission (Python + WaybackPy)

1. Install Python 3.11+.
2. Install dependencies:

```bash
pip install -r requirements.txt
```

3. Run submission:

```bash
python scripts/submit.py \
	--inventory-dir inventory \
	--max-runtime-minutes 335
```

WaybackPy is used for lookup and Save Page Now operations.

## Internet Archive Key

- Optional CLI flag: --ia-key
- Optional environment variable: IA_KEY
- Authenticated runs default to faster pacing (0.35s) than unauthenticated (2.5s).

## Sharding For Distributed Community Archiving

Use deterministic sharding to split URL processing across forks/runners:

```bash
python scripts/submit.py --inventory-dir inventory --shard-count 10 --shard-index 0
python scripts/submit.py --inventory-dir inventory --shard-count 10 --shard-index 1
python scripts/submit.py --inventory-dir inventory --shard-count 10 --shard-index 2
```

Each URL is assigned by hash(url) % shard_count.

## GitHub Actions Setup

Two independent workflows:

- .github/workflows/crawl.yml
	- Go discovery only
	- Runs every 12 hours and on manual dispatch
	- Commits inventory updates

- .github/workflows/archive.yml
	- Python submission only
	- Runs every 6 hours and on manual dispatch
	- Uses IA_KEY from repository secrets
	- Commits archive progress

Set repository secret IA_KEY if available.

## Fork-And-Run

1. Fork this repository.
2. Enable Actions in the fork.
3. Optionally add IA_KEY secret.
4. Adjust shard settings per fork to reduce overlap.
5. Let scheduled workflows run continuously.

## Status Output Example

```text
-- RPG Maker Forum Preservation - Status ---------------------
	Total URLs discovered :     142,381
	Archived              :      98,210
	Pending               :      41,923
	Failed                :       2,248
	Excluded              :           0
	Progress              : [####################------------] 68.9%

	By type:
		thread             :  81,004 /  95,230 archived
		forum              :   8,100 /   9,400 archived
		attachment         :   6,300 /   8,100 archived
		category           :     812 /   1,051 archived
		member             :   2,994 /  28,600 archived
-------------------------------------------------------------
```

## Quality Checks

```bash
go test ./...
go vet ./...
python -m unittest discover
python -m py_compile scripts/*.py
```

## License

GPL v3 [LICENSE]
