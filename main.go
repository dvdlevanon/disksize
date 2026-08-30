// Command disksize is a minimal terminal UI that lists every block device
// and partition on the system with its capacity and, where a filesystem is
// mounted, a colored usage bar.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const refreshInterval = 3 * time.Second

// Special rune values sent down the keys channel for keys that have no
// single-byte representation.
const (
	keyUp rune = -(1 + iota)
	keyDown
)

func main() {
	fd := int(os.Stdin.Fd())
	st, err := enableRawMode(fd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "disksize: failed to enter raw mode:", err)
		os.Exit(1)
	}
	defer st.restore()

	fmt.Print("\x1b[?1049h\x1b[?25l") // alternate screen, hide cursor
	defer fmt.Print("\x1b[?25h\x1b[?1049l")

	sigCh := make(chan os.Signal, 4)
	signal.Notify(sigCh, syscall.SIGWINCH, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	keys := make(chan rune, 16)
	go readKeys(os.Stdin, keys)

	scroll := 0
	devices := loadDevices()
	draw(devices, &scroll)

	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()

	for {
		select {
		case sig, ok := <-sigCh:
			if !ok {
				return
			}
			if sig == syscall.SIGWINCH {
				draw(devices, &scroll)
			} else {
				return
			}

		case <-ticker.C:
			devices = loadDevices()
			draw(devices, &scroll)

		case k, ok := <-keys:
			if !ok {
				return
			}
			switch k {
			case 'q', 3: // q or Ctrl-C
				return
			case keyUp:
				if scroll > 0 {
					scroll--
				}
				draw(devices, &scroll)
			case keyDown:
				scroll++
				draw(devices, &scroll)
			}
		}
	}
}

// readKeys reads raw bytes from f and translates arrow-key escape
// sequences into keyUp/keyDown, forwarding everything else byte-for-byte.
func readKeys(f *os.File, out chan<- rune) {
	defer close(out)
	buf := make([]byte, 1)
	state := 0 // 0 = normal, 1 = saw ESC, 2 = saw ESC [
	for {
		n, err := f.Read(buf)
		if err != nil || n == 0 {
			return
		}
		b := buf[0]
		switch state {
		case 0:
			if b == 0x1b {
				state = 1
				continue
			}
			out <- rune(b)
		case 1:
			if b == '[' {
				state = 2
			} else {
				state = 0
				out <- 0x1b
			}
		case 2:
			switch b {
			case 'A':
				out <- keyUp
			case 'B':
				out <- keyDown
			}
			state = 0
		}
	}
}

// draw renders one full frame: a header line followed by as many device
// rows as fit, honoring *scroll (clamped in place to the valid range).
func draw(devices []Device, scroll *int) {
	rows, cols, err := getWinsize(int(os.Stdout.Fd()))
	if err != nil || cols <= 0 {
		cols = 80
	}
	if err != nil || rows <= 0 {
		rows = 24
	}

	visible := rows - 1
	showHeader := true
	if visible < 1 {
		visible = rows
		showHeader = false
	}

	total := len(devices)
	maxScroll := total - visible
	if maxScroll < 0 {
		maxScroll = 0
	}
	if *scroll > maxScroll {
		*scroll = maxScroll
	}
	if *scroll < 0 {
		*scroll = 0
	}

	end := *scroll + visible
	if end > total {
		end = total
	}
	view := devices[*scroll:end]

	var b strings.Builder
	b.WriteString("\x1b[H\x1b[J")

	if showHeader {
		header := fmt.Sprintf("disksize — %d device(s) — q:quit  ↑/↓:scroll", total)
		if total > visible {
			header += fmt.Sprintf("  [%d-%d/%d]", *scroll+1, end, total)
		}
		b.WriteString(truncate(header, cols))
		b.WriteString("\r\n")
	}

	for _, d := range view {
		b.WriteString(formatRow(d, cols))
		b.WriteString("\r\n")
	}

	os.Stdout.WriteString(b.String())
}
