# prd

A lightweight, continuously-updating terminal dashboard for the GitHub pull
requests you care about. Built to live in a terminal tab all day.

<p align="center"><em>prd running against a real repo</em></p>

```
 PRD — lindy-ai/lindy                                                                refreshed 7s ago

 ACTIVE

 ❯ #28391  Guardrail select not updating
            ✓ CI     ✓ approved     ✓ mergeable        GREEN

   #28372  Fix personal MCP migration
            ◷ CI     ✓ approved     ✓ mergeable        RUNNING

   #28351  Integration account picker
            ✕ CI     ✓ approved     ✓ mergeable        CI FAIL

 WAITING

   #28294  New Home cleanup
            ✓ CI     ◷ review       ✓ mergeable        REVIEW

 PARKED

   #28114  Integration refactor
            ✓ CI     — draft        —                  DRAFT

──────────────────────────────────────────────────────────────────────────────────
 j/k move · 1 active · 2 waiting · 3 parked · h/l category · enter open · c checks · v detail · r refresh · / filter · ?…
```

`prd` uses the installed **GitHub CLI (`gh`)** as its only GitHub transport and
auth layer — it never touches credentials, OAuth, or the GitHub API directly. It
keeps your personal organization (which PR is ACTIVE / WAITING / PARKED) in a
small local JSON file, keyed per repository.

## Prerequisites

- **Go** 1.23+ (only to build)
- **GitHub CLI** installed: https://cli.github.com
- Authenticate once:

  ```sh
  gh auth login
  ```

## Installation

```sh
go install github.com/bgar324/prd/cmd/prd@latest
```

Or build from a checkout:

```sh
git clone https://github.com/bgar324/prd
cd prd
go install ./cmd/prd
```

`prd` is a single ~5 MB static binary with no runtime dependencies beyond `gh`.

## Usage

```sh
prd                          # dashboard for the current repo, your open PRs
prd --repo owner/repo        # choose a repository explicitly
prd --all                    # show all open PRs in the repo (not just yours)
prd --refresh 15s            # set the background refresh interval (default 25s)
```

Run `prd` from inside any git repository or worktree and it auto-detects the
GitHub repo (via `gh repo view`, falling back to the `origin` git remote). It
works correctly across multiple worktrees of the same repo.

## Keyboard shortcuts

| Key | Action |
| --- | --- |
| `j` `k` / `↑` `↓` | move selection |
| `1` `2` `3` | set selected PR to **active** / **waiting** / **parked** |
| `h` `l` / `←` `→` | shift the selected PR to the previous/next category |
| `C` | categorize — pick a bucket or create a custom one (e.g. "Project A") |
| `g` `G` | jump to top / bottom |
| `enter` / `o` | open the selected PR in your browser |
| `c` | detailed per-check view |
| `v` | PR detail panel |
| `y` | copy the selected PR's URL |
| `r` | refresh now |
| `/` | filter by number / title / branch / label, or a quick view: `all`, `failing`, `running`, `review`, `green`, `drafts` |
| `m` | merge the selected PR (confirmation modal — squash / merge / rebase, optional branch delete) |
| `d` | toggle draft / ready for review (confirmation) |
| `u` | update the PR branch from base (confirmation) |
| `?` | help |
| `esc` | clear filter / close a modal |
| `q` / `ctrl+c` | quit |

Destructive GitHub actions (`m`, `d`, `u`) always require an explicit confirm.
They can't fire from a single stray keypress. `enter`/`o` open a browser tab; if
you'd rather nothing ever auto-launch a browser, just don't press them.

## How status is derived

`prd` keeps **GitHub state** and **your personal categories** strictly separate.
Each refresh is a single batched `gh pr list --json …` call that pulls everything
(number, title, draft, review decision, mergeable, merge state, the full status
check rollup, labels, reviewers, …) — never one call per PR.

From that it derives, per PR:

- **CI column** — rolled up from the status check rollup: `✓ passing`, `✕ failing`,
  `◷ running`, or `— no checks`. A single `CANCELLED`/`STALE` check does **not**
  flip a PR to failing (matches `gh pr checks`).
- **Review column** — `✓ approved`, `✕ changes`, `◷ review`, or `— no review`.
- **Merge column** — `✓ mergeable`, `✕ conflict`, `◷ merge?`, or `— draft`.
- **Badge** — the dominant, most actionable state:

  | Badge | Meaning |
  | --- | --- |
  | `CONFLICT` | merge conflict |
  | `CI FAIL` | a required check is failing |
  | `CHANGES` | changes requested |
  | `DRAFT` | draft PR |
  | `RUNNING` | checks still running |
  | `REVIEW` | waiting on review |
  | `BLOCKED` | approved but blocked by another requirement |
  | `GREEN` | approved + mergeable + checks passing |

`c` opens an on-demand `gh pr checks` view per selected PR for individual checks.

## Categories

Open PRs default to **ACTIVE**. Assign them with `1`/`2`/`3` (or `h`/`l` to
nudge one bucket at a time). Categories persist locally per repository. When a
PR is merged or closed it disappears automatically and its stale category entry
is cleaned up.

### Custom categories

Beyond the three built-ins (active / waiting / parked) you can make your own —
e.g. one per project. Press **`C`** on a selected PR to open the category picker:

- `j`/`k` to move, `enter` to assign to the focused bucket
- `n` (or select **+ new category**) to type a name and create it, then the PR
  is filed into it
- `x` deletes a focused custom category (its PRs fall back to active); built-ins
  can't be deleted

Custom categories appear as their own sections (after the built-ins), and `h`/`l`
cycle through them too.

```json
{
  "version": 2,
  "repos": {
    "github.com/owner/repo": {
      "prs": {
        "28391": "active",
        "28294": "waiting",
        "28114": "project-a"
      },
      "customs": [
        { "key": "project-a", "title": "Project A" }
      ]
    }
  }
}
```

State is keyed by `host/owner/repo`, so the same PR number in different repos
never collides, and a malformed state file never bricks the app — it falls back
to empty state with a warning.

## Refresh behavior

- Fetches immediately on startup.
- Background refresh every 25s (configurable via `--refresh`); `r` forces one now.
- Old data stays visible until new data arrives — the screen never blanks.
- Overlapping refreshes are suppressed; a subtle `refreshing…` indicator shows
  activity and the last successful refresh time.
- Transient failures (network, rate limits) keep existing data and surface a
  non-destructive "last refresh failed" note.

## Architecture

```
cmd/prd/main.go        flags, config dir, launches Bubble Tea
internal/ghclient/     gh CLI wrapper: repo/user detect, batched PR fetch,
                       checks, merge/draft/update, clipboard, OS-open
internal/model/        domain PullRequest, CI + badge derivation, sort, filter,
                       category
internal/store/        local JSON persistence (per-repo, atomic, stale cleanup)
internal/tui/          Bubble Tea program: model, update, view, styles, list/nav
```

GitHub fetching, status derivation, persistence, and rendering are kept
separate. All subprocesses use `exec.CommandContext` for cancellation — no
`bash -c`.

## License

MIT
