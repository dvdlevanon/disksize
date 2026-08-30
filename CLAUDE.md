# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

disksize is a Linux terminal UI, written in Go, that shows a point-in-time
snapshot of block-device **capacity and usage** — every *mounted* disk and
partition on the system, its total size, and a colored usage bar. It is
the static-capacity counterpart to this author's `diskmon` (I/O
*throughput*, bmon-style) and `deskwatch`/`mempie` (live event/process
tracking) — no I/O rate, no history/graphs, no eBPF. A modest 3-second
refresh keeps the numbers from going stale; that's the entire "liveness"
story.

## Commands

### Build
- `make` / `make build` — `go build -o bin/disksize .`. No cgo, no non-Go
  runtime dependencies, no external Go modules at all (`go.mod` has none)
  — single static binary.
- `make run` — build + run.
- `make install` — `go install .`.
- `make clean` — remove `bin/`.

### Test / lint
- `go build ./...`
- `go vet ./...`
- `go test ./...`
- `gofmt -l -w .` — this repo is expected to stay gofmt-clean; run after edits.
- `make check` — fmt-check (CI-style, doesn't rewrite) + vet + test.
- `make tidy` — `go mod tidy` (currently a no-op; there's nothing to tidy).

There is no test suite checked in yet (see "Testing approach" below for
how this was actually verified during development) — `make test`/`make
check` will pass trivially until one exists.

### Running
`./bin/disksize` directly, never via `sudo` — it needs no privilege beyond
what any user already has to read `/sys/class/block`, `/proc/mounts`, and
statfs a mountpoint. Needs a real TTY (raw mode); running it
non-interactively won't show anything useful, and Ctrl-C doesn't generate
SIGINT in raw mode (ISIG is stripped) — the app reads byte `0x03` itself
instead (see `main.go`'s key switch). An agent in this kind of sandbox
typically has no real TTY either; verify behavior via a `pty.fork()`-driven
Python harness feeding bytes down the pty's master fd (see "Testing
approach"), not by trying to attach a real terminal.

## Architecture

Four files, one package (`main`), no `internal/`/`cmd/` split — deliberately
flat, matching how small the actual surface area is:

- **`devices.go`** — all data sourcing. `loadDevices()` is the entry point:
  reads `/sys/class/block/*`, cross-references `/proc/mounts`
  (`readMounts()`), statfs's every mounted device (`statfsUsedPct()`), and
  returns an ordered `[]Device` via `buildDeviceTree()`.
- **`render.go`** — pure formatting, no I/O: `humanBytes`, `usageColor`,
  `bgSeq`/`fgSeq` (24-bit truecolor escape builders), `displayLabel()`
  (mountpoint-over-device-name label choice), `truncate`/`padLeft`/
  `padRight`, and `formatRow()` (the one function that turns a `Device` +
  terminal width into a display line).
- **`term.go`** — raw termios (`TCGETS`/`TCSETS` via `syscall.Syscall` +
  `syscall.SYS_IOCTL`, not `golang.org/x/term`) and `TIOCGWINSZ` for
  terminal size. Hand-rolled on purpose — the brief said prefer this over a
  TUI framework given how simple the UI is, and it stayed simple enough
  that no library was ever needed.
- **`main.go`** — the event loop: `select` over a SIGWINCH/SIGINT/SIGTERM
  channel, a 3-second refresh ticker, and a keys channel fed by
  `readKeys()` (byte-at-a-time stdin decoding with a tiny 3-state machine
  to turn `ESC [ A`/`ESC [ B` into `keyUp`/`keyDown` without needing
  `VTIME`-based timeout tricks to disambiguate a lone Escape — arrow keys
  are the only escape sequence this app ever needs to recognize, so the
  state machine only needs to handle that one shape). `draw()` does the
  actual frame render: clamps scroll to the current device count/terminal
  height, then writes one `\x1b[H\x1b[J` + header + rows in a single
  `Stdout.Write`.

### Sharp edges worth knowing before touching this code

- **The on-screen label is the mountpoint, not the device name.**
  `displayLabel()` (`render.go`) returns `d.MountPoint` whenever it's set,
  falling back to `d.Name` only for the defensive case where it isn't (see
  the previous point - that shouldn't currently happen). `d.Name` still
  drives everything structural - sorting (`naturalLess`), parent-disk
  grouping (`buildDeviceTree`) - only the rendered text changed; don't key
  any logic off `displayLabel()`'s output, it's presentation-only.
- **Only devices with a mounted, statfs-readable filesystem are ever
  returned by `loadDevices()`** — an early version listed every device
  (mounted or not) and printed "no filesystem" for the rest, but that's
  mostly noise: an unmounted partition or a whole disk that's just a
  container for partitions has nothing to show. The `if !d.HasUsage {
  continue }` guard near the end of `loadDevices()`'s loop is the single
  place this is enforced — don't reintroduce a display path for
  `HasUsage == false` rows without a real reason, `formatRow()`'s
  `d.HasUsage` branches only exist now as a defensive fallback.
- **`dm-*` devices are filtered out by name prefix, unconditionally, before
  anything else runs.** Device-mapper nodes (LVM logical volumes,
  LUKS/crypt mappings) are a *view* onto other block devices, not physical
  storage of their own — showing one alongside the raw partition(s) that
  back it is redundant. This is a deliberate blunt instrument: it hides a
  `dm-*` row even in the one case where it's arguably the more useful of
  the two (e.g. a LUKS-encrypted partition's raw block device has no
  filesystem of its own to statfs, so only the `dm-*` mapping would ever
  have shown real usage) — accepted trade-off per explicit ask, not an
  oversight. If that case ever needs covering, it's a deliberate follow-up
  (e.g. only hiding a `dm-*` device when its backing device is *also*
  already shown), not a small patch.
- **A partition's parent disk is found via its `/sys/class/block/<name>`
  symlink target, never by string-munging the name.** `loadDevices()` reads
  the symlink (e.g. `../../devices/.../block/sda/sda1`) and takes
  `filepath.Base(filepath.Dir(target))` as the parent. A name-regex
  approach (strip trailing digits) was considered and rejected: it breaks
  on `nvme0n1p1` (parent is `nvme0n1`, which itself ends in a digit) and
  can't tell a real partition like `sda1` from a whole disk that just
  happens to have a numeric-looking name (`loop0`) without hand-maintaining
  a growing list of device-name conventions. The symlink is authoritative
  and needs none of that. Whether a device *is* a partition at all is a
  separate, equally direct check — existence of
  `/sys/class/block/<name>/partition` — never inferred from the name either.
- **Usage percentage is computed statfs-only, deliberately decoupled from
  the displayed capacity.** `statfsUsedPct()` returns `used / (used +
  Bavail)` — matching `df`'s `Use%`, which accounts for blocks reserved for
  root and so is not the same number as `used/Blocks`. The size shown next
  to the bar comes from `/sys/class/block/<dev>/size` (the partition's
  actual size), not from statfs's own `Blocks*Bsize` — a filesystem doesn't
  always use its whole partition, so these two numbers are allowed to
  disagree and both are individually correct for what they represent. Don't
  "simplify" by deriving one from the other.
- **Zero-size devices are dropped silently, in `loadDevices()`, before they
  ever become a `Device`.** An empty card reader or CD drive reports size 0
  in sysfs; there's nothing meaningful to show (no bar, capacity "0 B"), so
  it's filtered at the source rather than rendered as a degenerate row.
- **Device ordering is disk-then-its-partitions, not a flat alphabetical
  list, and sorting is natural (numeric-aware), not lexical.**
  `buildDeviceTree()` groups by parent first, then `naturalLess()` (in
  `devices.go`) orders siblings so `sda2` sorts before `sda10` — plain
  string comparison would put `sda10` first. Because `loadDevices()` only
  keeps mounted devices, a partition's own disk is now routinely *absent*
  from the scan (unmounted, filtered out above) — that's the **common**
  case for the "orphan partitions" path, not the rare edge case the
  original comment there described; the fallback (group by parent name,
  append at the end) was already exactly what's needed, no logic change
  required when the filtering above was added.
- **The usage bar is a painted terminal-cell background, not glyph
  characters, specifically because of a real Kitty complaint.** `formatRow`
  writes `bgSeq(color)` + spaces for the filled portion, `bgSeq(barTrack)` +
  spaces for the rest, then one `colorReset` — no `█`/`░` anywhere. An
  earlier version built the bar out of those block-drawing characters, and
  it looked visibly uneven specifically in Kitty (glyph hinting/tiling for
  that character range isn't pixel-identical across terminals, which shows
  as seams or uneven shading once you stack many of them edge-to-edge for a
  bar). A solid background rectangle has no glyph to mis-render — it looks
  identical in Kitty, Alacritty, GNOME Terminal, tmux, etc. This does mean
  the bar requires 24-bit truecolor support (`\x1b[48;2;r;g;bm`), not just
  256-color — every terminal this was actually tested against supports it,
  but if disksize ever needs to run somewhere that doesn't, this is the
  code path to revisit (fall back to `\x1b[48;5;Nm` 256-color, or back to
  glyphs) rather than something to "simplify" without noticing why it's
  built this way.
- **`formatRow()`'s width degradation is staged, not a single threshold.**
  Order: shrink the bar first (down to a `minBar` floor), then shrink the
  name column, then — only below 20 columns total — abandon the whole
  column layout for a bare `name size` string. If you change any of the
  fixed column widths (`nameW`/`sizeW`/`pctW`) in `formatRow`, keep this
  order; collapsing straight from full layout to the bare fallback would
  make mid-size narrow terminals (30-50 cols, a real tmux-pane width) look
  worse than necessary.
- **Ctrl-C is read as a plain byte (`0x03`), not caught as `SIGINT`, while
  the terminal is in raw mode** — `ISIG` is deliberately stripped in
  `enableRawMode()` (`term.go`) along with echo/canonical mode, so the
  kernel never turns Ctrl-C into a signal in the first place; `main.go`'s
  key switch treats `'q'` and `3` identically. `SIGINT`/`SIGTERM` are still
  handled (for e.g. an external `kill`), just not as the source of Ctrl-C.
- **No locking anywhere, and none should be needed.** The keys channel and
  the signal channel are the only cross-goroutine communication; `devices`
  and `scroll` are only ever read or mutated from `main()`'s own `select`
  loop. If you find yourself wanting a mutex here, something's
  architecturally off — same discipline this author's other TUI tools
  (`deskwatch`, `mempie`) follow.

## Testing approach

No automated tests exist yet. During development, behavior was verified
against the real, running system's actual devices/mounts (there's no
synthetic-fixture layer over `/sys`/`/proc` the way `mempie` has one over
`/proc/meminfo`) via two methods, both worth reusing if you touch this
code:

- **Pure functions** (`formatRow`, `naturalLess`, `humanBytes`,
  `statfsUsedPct`'s math, etc.) — exercised with a throwaway `_test.go`
  calling `loadDevices()` directly and printing `formatRow()` output at
  several widths (100/40/18 columns), deleted before committing. A real
  `_test.go` with `go-cmp`/table-driven assertions on synthetic `Device`
  values would be the natural next step if this repo grows a test suite.
- **The interactive loop** (raw mode, SIGWINCH, arrow-key scroll, quit) —
  a `pty.fork()`-based Python harness: fork a child running the binary
  under a real pty, `fcntl(fd, TIOCSWINSZ, ...)` + `os.kill(pid,
  SIGWINCH)` to resize, `os.write(fd, b"\x1b[B")` / `b"q"` to send
  keystrokes, and read the pty master fd back to inspect the rendered
  ANSI. This is what caught that resize/scroll/quit all worked correctly
  end-to-end — there's no Go-side terminal simulation library in play here
  (unlike `mempie`'s `tcell.SimulationScreen` for its UI-chrome tests, this
  app has no tcell dependency to begin with).
