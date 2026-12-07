# git-slate Quickstart & Reference (English)

`git-slate` is a zero-source-credential push deployment tool (CLI + Desktop GUI) designed for multi-host and isolated-intranet deployments. Delivery hosts require only POSIX `sh` and `tar` — no `git` and no `git-slate`.

## 3-Command Quickstart

```bash
# 1. Initialize host directories and install a restricted SSH public key
git slate setup-host robot-a1 --pubkey ~/.ssh/id_ed25519.pub

# 2. Check status across environments (unreachable hosts show cached state marked stale)
git slate status prod

# 3. Deploy an origin-verified tag to currently reachable hosts
git slate release prod v1.0.0
```

## Command Cheat Sheet

- `git slate setup-host <target> [--pubkey <file>] [--from <cidr>]`
- `git slate release <env> <tag> [--targets ...] [--group ...] [--network ...] [--only-pending] [--only-failed] [--parallel N] [--break-lock] [--yes]`
- `git slate status [env]`
- `git slate log <target>`
- `git slate rollback <target> [<tag>] [--yes]`
- `git slate check-host <target>` (read-only, redacted credential audit)
- `git slate adopt <target> [--from <dir>] [--dry-run] [--yes]`
- `git slate doctor`
- `git slate gui`

All commands accept `--json`, `--config <path>`, and `--lang zh-CN|en`. Non-TTY invocations requiring confirmation must pass `--yes`.

## Exit Codes & Common Error Codes

| Exit Code | Meaning | Common Error Codes |
|---|---|---|
| `0` | Success (including partial unreachable skips) | — |
| `2` | Argument, config, or local environment error | `SLATE_CFG_001`, `SLATE_CFG_002`, `SLATE_ENV_101` |
| `3` | Hard check failed (dirty worktree, tag not on origin, missing git identity) | `SLATE_CHK_201`, `SLATE_CHK_202`, `SLATE_CHK_203` |
| `4` | Network, auth, or lock error (including all selected hosts unreachable) | `SLATE_NET_401`, `SLATE_NET_402`, `SLATE_NET_405` |
| `5` | No changes (all reachable hosts already on target tag) | `SLATE_NOOP_501` |
| `6` | Failed before switching `current` (old release untouched) | `SLATE_DEP_601` |
| `7` | Failed after switch and automatically rolled back | `SLATE_DEP_701` |
| `8` | Rollback failed (highest severity; manual intervention required) | `SLATE_DEP_801` |
