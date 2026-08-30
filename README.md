# disksize

A minimal terminal UI that lists every mounted block device/partition on
the system with its capacity and a colored usage bar.

It's the static-capacity counterpart to `diskmon` (which covers disk I/O
*throughput*). `disksize` shows a point-in-time snapshot of how big each
device is and how full it is — nothing about I/O rate, no history/graphs.

## What it shows

One line per mounted device, labeled by where it's mounted rather than its
device node name — that's what you actually think of a filesystem as
("/home", not "nvme0n1p2"):

```
disksize — 6 device(s) — q:quit  ↑/↓:scroll
  /boot/efi         512.00 MiB ████░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░    9%
  /                  93.13 GiB ███████████░░░░░░░░░░░░░░░░░░░░░░░░░░░░   27%
  /home               1.00 TiB ███████████████████████████░░░░░░░░░░░░   66%
  /mnt/windows      141.04 GiB ████████████████████████████████░░░░░░░   72%
  /mnt/usb1           7.28 TiB █████████████████████████████░░░░░░░░░░   71%
```

(the bar itself is a plain solid-color rectangle in the real terminal — see
"Rendering" below for why it's drawn that way instead of with block
characters like the ASCII art above.)

- **Mount point** — where the device is mounted (from `/proc/mounts`), a
  much more recognizable label than the underlying device node name. A
  long path truncates from the right (`…`) if it doesn't fit.
- **Capacity** — total size of the partition, human-readable
  (KiB/MiB/GiB/TiB…), read from `/sys/class/block/<dev>/size`.
- **Usage bar** — used space fetched live via `statfs()` on the mountpoint,
  not inferred from partition size — a filesystem doesn't always use its
  whole partition. The percentage matches `df`'s `Use%` (`used / (used +
  available)`, which accounts for space reserved for root).

Only devices with a mounted, statfs-readable filesystem are listed —
there's nothing to show for one that isn't mounted, so it's left out
rather than shown with an empty bar. This also means:

- **Whole disks are hidden unless mounted directly** (unusual, but
  supported) — a disk that's just a container for partitions has no
  filesystem of its own and won't appear as its own row.
- **Device-mapper devices (`dm-*`) are always skipped** — LVM/LUKS/crypt
  mappings are a view onto other block devices, not physical storage of
  their own, so listing them alongside what backs them would be redundant.
- Zero-size devices (e.g. an empty card reader or CD drive) are skipped.

Bar color by usage:

| Usage    | Color  |
|----------|--------|
| < 70%    | green  |
| 70–89%   | amber  |
| ≥ 90%    | red    |

Data refreshes automatically every 3 seconds, and the layout reflows
immediately on terminal resize.

## Rendering

The bar is painted as a 24-bit-color terminal cell *background* (plain
spaces), not drawn with block-drawing glyphs (`█`/`░`). A solid-color
rectangle renders identically in every terminal — Kitty included — because
there's no glyph involved at all; block characters were tried first and
looked inconsistent across terminals (font hinting/tiling differences show
up as seams or uneven shading when a bar is built out of them). This needs
a terminal with 24-bit truecolor support, which is the default in every
terminal this was tested against (Kitty, GNOME Terminal, Alacritty,
foot, tmux).

## Layout

Everything scales to the current terminal width — the bar stretches or
shrinks so each line fits, with no fixed column widths. If the terminal is
too short to show every device at once, scroll with the arrow keys. In a
very narrow terminal the display degrades gracefully: the bar shrinks
first, then the mount point truncates, and below about 20 columns it falls
back to just `mountpoint size`.

## Build

Requires Go 1.21+. No external dependencies — pure standard library,
compiles to a single static binary.

```sh
make build       # -> bin/disksize
```

(or plain `go build -o disksize .` if you'd rather skip the Makefile)

## Run

```sh
make run          # builds, then runs bin/disksize
./bin/disksize    # or run the binary directly once built
```

## Other Makefile targets

| Target        | Does |
|---------------|------|
| `make test`   | `go test ./...` |
| `make vet`    | `go vet ./...` |
| `make fmt`    | `gofmt -w .` |
| `make check`  | fmt-check + vet + test (pre-flight bundle) |
| `make install`| `go install .` |
| `make clean`  | remove `bin/` |

## Keybindings

| Key           | Action |
|---------------|--------|
| `↑` / `↓`     | Scroll the device list |
| `q` / `Ctrl-C`| Quit |

## Platform

Linux only — it reads `/sys/class/block`, `/proc/mounts`, and uses the
Linux `statfs()`/termios/ioctl syscalls directly (no TUI framework).
