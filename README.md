# rpgmaker-forum-archiver

Archiver for `https://forums.rpgmakerweb.com` that crawls XenForo URLs and submits discovered pages to the Internet Archive Save Page Now API.

## Requirements

- Go 1.22+

## Commands

```bash
archiver crawl
archiver submit
archiver run
archiver status
```

`run` is also the default command when no subcommand is provided.

### Global flags

- `--db PATH` (default: `state.db`)
- `--ia-key ACCESS:SECRET` (or `IA_KEY` environment variable)
- `--crawl-rate FLOAT` seconds between forum requests (default: `2.0`)
- `--log-level STRING` one of `debug|info|warn|error` (default: `info`)

## URL handling

The crawler normalizes all discovered links by:

- accepting only host `forums.rpgmakerweb.com`
- forcing `https`
- removing query parameters and fragments

Supported XenForo URL classes:

- thread and thread page
- attachment
- forum and forum page
- category
- member

Queue state is persisted in SQLite (`urls` + `crawl_state`) and can be resumed across interrupted runs.

## Internet Archive submission modes

- **Unauthenticated:** `GET https://web.archive.org/save/<url>` at 1 request / 2.5 seconds
- **Authenticated (`IA_KEY` set):** `POST https://web.archive.org/save` with `Authorization: LOW <key>`

## GitHub Actions

Workflow: `.github/workflows/archive.yml`

- supports manual trigger (`workflow_dispatch`)
- runs hourly (`schedule`)
- builds once per run and reuses the compiled binary for `run` and `status`
- bounds each archive execution to 45 minutes to control GitHub Actions minute usage
- restores and updates `state.db` using GitHub Actions cache keys, so progress survives between runs
