<div align="center">

# wsg

**One folder per branch. Work on everything at once.**

A thin, fast layer over `git worktree` for people running parallel work —
several features, several agents, no stepping on each other.

[![ci](https://github.com/SiddarthAA/wsg/actions/workflows/ci.yml/badge.svg)](https://github.com/SiddarthAA/wsg/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/SiddarthAA/wsg)](https://github.com/SiddarthAA/wsg/releases/latest)

</div>

---

## Why

Branch switching is destructive. Your files change under you, your dev server
restarts, your build cache dies. If something else is editing that directory —
an agent, a watcher, a test runner — it gets very confused very fast.

`git worktree` fixes this by giving each branch its own directory backed by one
shared history. But the raw ergonomics are bad enough that nobody uses it.
`wsg` makes it a two-word command.

```
~/work/acme/
├── .wsg/           # shared git history, config
├── main/           # ← branch: main
├── feat-auth/      # ← branch: feat/auth
└── fix-login/      # ← branch: fix-login
```

Three real working copies. One download. Point an agent at each — they
physically cannot touch each other's files.

---

## Install

```sh
go install github.com/SiddarthAA/wsg@latest     # or @v0.1.0 to pin
```

Or from a checkout:

```sh
go install .        # lands in $(go env GOPATH)/bin
```

Needs **Go 1.21+** to build, and **git 2.17+** on `PATH` to run. wsg drives real
git rather than reimplementing it, so credential helpers, SSH agents and LFS
filters behave exactly as they do by hand.

2.17 is where `git worktree remove` landed, in 2018; everything else wsg calls
is older still. Every distribution still receiving updates clears that easily —
Ubuntu 20.04 ships 2.25, Debian 10 ships 2.20 — so this is a floor, not a
warning.

Then add the shell hook so `wsg switch` can actually move you into the folder:

```sh
echo 'eval "$(wsg shell-init zsh)"'  >> ~/.zshrc      # or bash
echo 'wsg shell-init fish | source'  >> ~/.config/fish/config.fish
```

Without this, everything still works — you just don't get moved.

---

## Quickstart

```sh
mkdir ~/work/acme && cd ~/work/acme
wsg init git@github.com:you/acme.git
```

Downloads history into `.wsg/`, creates `main/`, drops you in it.

```sh
wsg switch -c feat-auth          # new branch, new folder, you're in it
wsg switch -c fix-login          # another one
wsg switch feat-auth             # jump back — instant, no checkout
```

```sh
wsg ls
```

```
  acme · 3 worktrees                        main ← base

● feat-auth      3 changed  ↑2              12m ago
  fix-login      clean      ↓4               1h ago
  main           clean                       2d ago
```

```sh
wsg sync                         # catch everything up
wsg delete feat-auth             # PR merged, clean it up
```

That's the whole tool.

---

## Commands

### `wsg`

With no arguments, prints the welcome screen: the logo in ASCII, the version,
the six commands you'll actually use, and — when you're standing inside a
workspace — a live line telling you where you are.

```
  origin · 3 worktrees · on feat-auth (2 changed)
```

The artwork is drawn from `internal/logo/logo.jpg`, rendered at run time rather
than baked into a string — replace that file, rebuild, and the splash changes.
Nothing about the picture is assumed: the ink threshold is measured from the
image, light-on-dark and dark-on-light are detected rather than configured, and
shading is dithered into braille dot density.

Exits `0`. Cells are shaded white by ink density, degraded to xterm's greyscale
ramp, then to plain and bold white, then to nothing at all off a TTY or under
`NO_COLOR`.

### `wsg init [url]`

Sets up a workspace in the current directory. With a URL, also clones. Refuses
to run in a non-empty directory.

The remote is checked before anything is written to disk, so a typo'd URL costs
a round trip rather than a half-built workspace.

Peeks at your repo and *suggests* `post_create` — sees `pnpm-lock.yaml`, writes
`pnpm install` into the config as a comment. Sees `go.mod`, suggests nothing.
Uncomment it if you want it; nothing runs until you do.

### `wsg add <url>`

Clones the repo if `init` was run bare. Creates the base branch worktree and
moves you into it. One repository per workspace.

### `wsg switch <branch>`

The command you'll actually use. Resolves in order:

1. Folder already exists → just move you there
2. Local branch exists → create the folder
3. Branch exists on origin → create the folder, set up tracking
4. Nothing found → error, suggests how to create it

Steps 1 and 2 are answered from local state, so jumping back to a folder you
already have never touches the network. When the answer might be on the remote,
wsg fetches first if the last fetch was over 60s ago — so a branch your teammate
pushed five minutes back just works. `--no-fetch` to skip.

```sh
wsg switch feat-auth              # jump, or give the branch a folder
wsg switch their-branch           # pull down a remote branch
```

### `wsg switch -c <new> [base]`

Creates a branch and its folder. With no base it uses your configured one. This
is the only way switch creates anything — without `-c` it will never invent a
branch, so a mistyped name is an error rather than a new branch you did not
want, and a stray second word is an error rather than a base.

A base is looked up as `origin/<base>`, then a local branch, then any revision —
so a tag or a commit works too. If it is not found, wsg fetches once and looks
again, because the 60-second staleness window can easily be newer than a branch
a teammate pushed a minute ago.

The new branch starts from `origin/<base>` when that exists, so it is branched
off what the team has rather than off whatever your local base last
fast-forwarded to. It gets **no upstream** — `wsg switch -c hotfix` is a new
branch, not a second name for `main`.

```sh
wsg switch -c hotfix              # off the configured base
wsg switch -c hotfix release-2.1  # off another branch
wsg switch -c hotfix v1.4.0       # off a tag
wsg switch -c foo --no-hooks      # skip the install step
wsg switch foo --dir custom       # pick the folder name yourself
```

### `wsg ls [--json]`

Every worktree: branch, dirty file count, ahead/behind, last commit age.
`●` marks where you are.

### `wsg what [--json]`

Answers "where am I". The repository, the folder and branch you are standing in,
how that folder stands, and the workspace around it.

```
  agenteye   git@github.com:you/agenteye.git

  here          feat-auth  ·  branch feat/auth
  state         3 changed  ·  ↓2 behind origin/feat/auth
  workspace     ~/work/agenteye
                4 worktrees  ·  base main
  fetched       12m ago
```

At the workspace root it says so and points at `wsg switch` rather than erroring
— "at the root" is a valid answer to the question.

Where `ls` shows every folder and the splash gives a one-line summary, this is
the card for the one you are in. Read-only, no lock, no network.

### `wsg pr <number>`

Gives a pull request its own folder, without disturbing the one you are in.

```sh
wsg pr 559
```

```
✓ rename-deployment-and-version  #559 rename: generation → deployment · tracking origin/… · clean
```

This is the point of the command: `gh pr checkout` runs a `git checkout`, which
switches **the folder you are standing in**. In a wsg workspace that is exactly
the destructive move worth avoiding — your `main/` folder ends up on someone
else's branch, and any agent working there has the ground moved under it.

**A pull request from the same repository is just a branch.** It lands in the
folder `wsg switch` would have made, tracks origin, and `git push` works. Run
either command and you end up in one place.

**A pull request from a fork has no branch here.** GitHub publishes it at
`refs/pull/<n>/head`, which plain git can fetch, so it becomes a local branch
`pr-<n>` in a folder of the same name — with no upstream, since you cannot push
to someone else's fork.

The GitHub CLI is used when installed, to learn the branch name and title.
Without it everything still works; folders are just named `pr-<n>`.

Re-running navigates and changes nothing. To pick up new commits on a fork's
pull request, `wsg delete pr-<n>` and run it again.

Not on GitHub? `refs/pull/<n>/head` is a GitHub convention, so `wsg pr` says so
rather than guessing. Use the branch directly:

```sh
wsg switch their-branch
```

### `wsg path <branch>`

Prints the path and nothing else. For scripts and agents, which don't have the
shell hook.

```sh
cd $(wsg path feat-auth)
claude --cwd "$(wsg path fix-login)"
```

### `wsg fetch`

Downloads from origin and prunes remote-tracking branches whose counterparts are
gone. Changes no files. You'll rarely run this directly.

### `wsg pull [branch | --all]`

Updates working folders with what's been fetched. **Fast-forward only** — never
auto-merges, never rebases. A conflict in a folder you aren't looking at is
worse than being told to go look at it.

Skips folders with uncommitted changes rather than failing. Reports at the end.
With no argument, updates the folder you're standing in.

### `wsg sync [--json]`

`fetch` + `pull --all`. This is the one you'll type.

```
✓ main         updated 4 commits
⊘ fix-login    skipped (12 uncommitted changes)
⚠ feat-auth    diverged — upstream rewritten, needs manual reset
✗ old-spike    upstream gone (deleted on remote)
· gone-folder  pruned (folder deleted by hand)

1 updated · 1 skipped · 1 pruned · 2 need attention
```

The report is the point. It tells you where to go look.

| | |
|---|---|
| `✓` | fast-forwarded or already current |
| `⊘` | skipped — uncommitted changes, or no upstream |
| `⚠` | diverged — upstream was force-pushed, resolve by hand |
| `✗` | upstream branch deleted on the remote |
| `·` | pruned — folder deleted by hand, stale metadata cleared |

Sync also clears the git metadata left behind by folders you deleted by hand,
reporting each as `· pruned`. It is the one command that walks every folder, so
it is where a stale entry actually gets noticed — and a stale entry silently
blocks recreating that branch's folder later.

Exits `4` if anything diverged. A skipped folder or a deleted upstream is a
finding, not a failure, and exits `0` — a script that treated those as errors
would break on a perfectly healthy workspace.

### `wsg delete <branch>`

Removes the folder and the local branch.

Refuses if there are uncommitted changes or unpushed commits — `--force` to
override. Refuses on the base branch. Never touches the remote unless you pass
`--remote`. If you're standing in the folder, moves you out first.

### `wsg shell-init <bash|zsh|fish>`

Prints the shell function that lets `switch` move you. Eval it in your rc file.

---

## Configuration

`.wsg/config.toml` starts empty. Every setting is present but switched off, with
commented examples beside it — including the install step wsg guessed from your
repository, written as a comment rather than turned on. A fresh workspace never
runs anything you did not ask it to.

```toml
[repo]
url  = "git@github.com:you/acme.git"
base = "main"

[worktree]
# link: symlinked from .wsg/shared/, so one file is shared by every
# folder. The right default for secrets: edit it once, everywhere sees it.
#   link = [".env"]
link = []

# copy: an independent copy per folder, for the rare file that genuinely
# differs between branches.
#   copy = ["local.db"]
copy = []

# post_create: shell commands run in each new folder, in order, stopping
# at the first failure. Skip them for one run with --no-hooks.
# This repository looks like it wants:
#   post_create = ["pnpm install --prefer-offline"]
post_create = []
```

### The problem this solves

A fresh worktree only contains files git tracks. Everything gitignored —
`node_modules`, `.venv`, `.env` — isn't there. Without config, every new branch
folder is broken until you manually install and copy secrets in.

### `post_create`

Shell commands run in the new folder right after it's created. In order,
stopping at the first failure.

```toml
post_create = [
  "pnpm install",
  "pnpm run codegen",
]
```

Blocks until done — better than handing you a half-ready folder. If it fails,
the folder is kept, not deleted; you get a non-zero exit and can re-run.
`--no-hooks` skips it.

Each command runs under `sh -c` with `WSG_ROOT`, `WSG_DIR`, `WSG_BRANCH`,
`WSG_BASE` and `WSG_SHARED` set.

### `link` and `copy`

For files that aren't in git but every branch needs. Both are backed by a shared
store at `.wsg/shared/`, seeded from your base branch's folder the first time
each entry is needed.

**`link`** symlinks from that store. One file, all branches see it. Edit it
once. This is the right default for `.env` — copies go stale silently and you
won't notice for two weeks. Seeding moves the real file into the store and
leaves a symlink in the base folder too, so no folder is a special case.

**`copy`** makes an independent copy, for the rare file that genuinely differs
per branch. Seeding copies it into the store and leaves your base folder's file
alone, so editing it there doesn't quietly rewrite the template every later
folder is built from.

Tracked files are refused — moving one into the store would show up as a
deletion in `git status`.

---

## Exit codes

Stable API. Script against them.

| | |
|---|---|
| `0` | success |
| `1` | general error |
| `2` | misuse — bad flags or arguments |
| `3` | blocked — dirty tree or unpushed commits |
| `4` | diverged |
| `5` | not a wsg workspace |

---

## Reviewing pull requests

`wsg pr <number>` is the short way. If you would rather not have wsg know about
GitHub at all, the plain-git equivalent is one line, because a same-repo pull
request is only ever a branch:

```sh
wsg switch "$(gh pr view 559 --json headRefName -q .headRefName)"
```

Worth a shell function if you do it often:

```sh
prw() { wsg switch "$(gh pr view "$1" --json headRefName -q .headRefName)"; }
```

Both give you a dedicated folder and leave every other one alone. `wsg pr` adds
fork support, which the one-liner cannot do — a fork's branch does not exist on
your remote for `switch` to find.

**What not to do:** `gh pr checkout` inside a worktree. It works, in the sense
that it does what it says — it checks the branch out in *that folder*, replacing
whatever was there.

---

## Scripts and agents

wsg works headless. No prompts anywhere, ever.

- `--json` on `ls` and `sync` — structured output on stdout, human text on stderr
- `wsg path` resolves directories without the shell hook
- Spinners collapse to one result line per step off a TTY, in CI, or piped, so
  logs never contain cursor control; colour also goes on `NO_COLOR`
- `post_create` output is captured and shown only when a step fails
- Concurrent invocations are safe — mutating commands take a lock; `ls` and
  `path` don't, so they stay responsive while a `switch` is installing

---

## How it works

One bare clone in `.wsg/repo.git` holds all history. Each branch folder is a
`git worktree` pointing at it. Nothing is duplicated — a second branch costs a
checkout, not a download.

Inside a folder you have a completely normal git repo. `git add`, `git commit`,
`git push`, all of it. wsg only manages the folders themselves.

**wsg manages the set of worktrees. git manages what's inside one.** There is no
`wsg push` and there never will be.

### No state file

Everything is derived from git itself. Delete a folder with `rm -rf` and `wsg
ls` reports it missing, `wsg sync` prunes the stale metadata, and `wsg switch`
recreates it with its commits intact — there's no separate bookkeeping to fall
out of sync.

Whether a folder exists is checked against the filesystem rather than taken
from git's `prunable` annotation, which older git does not report at all. Even a `--dir` custom folder name is read back out of `git worktree list`
rather than recorded anywhere.

The 60-second fetch window is the modification time of `FETCH_HEAD`.

### Branch names with slashes

`feat/auth` becomes the folder `feat-auth`. Only `/` gets mapped; git already
forbids the other troublesome characters.

If that collides with a real branch named `feat-auth`, wsg errors rather than
guessing. Use `--dir` to pick a name.

---

## Known limits

- **Submodules** and **Git LFS** interact badly with worktrees. wsg warns if it
  detects them.
- **Disk** — each folder gets its own `node_modules`. pnpm's hardlinked store
  makes this nearly free; npm and yarn will use real gigabytes. Symlinking
  `node_modules` between branches is not the answer — differing deps silently
  poison each other.
- **`.git` is a file**, not a directory, inside a worktree. A few tools assume
  otherwise.
- **Unix only.** No Windows.
- **git 2.17+.** The floor is `git worktree remove`, from 2018. wsg checks the
  filesystem rather than trusting git's newer `prunable` annotation, so a folder
  you delete by hand is noticed on any version.

---

## Development

```sh
go build ./...
go test -race ./...                        # drives real git repos in temp dirs
go test -coverpkg=./... -cover ./...       # ~79% across every package
```

Most of the suite is integration tests: each one builds a real upstream
repository and a real workspace under `t.TempDir()`. wsg is a thin layer over
git, so stubbing git out would test almost nothing that matters — worktree
bookkeeping, tracking configuration and fast-forward rules are exactly where
the behaviour lives.

A few things worth knowing if you are changing tests:

- Concurrency is proven with real processes. `TestMain` re-execs the test
  binary as `wsg`, because the workspace lock is a file lock and goroutines
  might share an open file description.
- The emitted shell hooks are parsed by the shells they target. Any shell that
  is not installed is skipped, so run the suite where `bash`, `zsh` and `fish`
  all exist — CI does.
- The logo renderer has no golden file. Artwork changes constantly, so the
  tests assert invariants instead: the block stays rectangular, keeps the
  source aspect ratio, and actually contains ink.

### Contributing

`main` is protected: no direct pushes, and CI on linux and macOS must be green
before a pull request can merge. PRs land by rebase, so each commit stays on
`main` individually — please keep them separately buildable.

---

## License

MIT
