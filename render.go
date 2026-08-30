package main

import (
	"fmt"
	"strconv"
	"strings"
)

// rgb is a 24-bit color used for the usage bar. Colors are painted as
// terminal cell *backgrounds* (plain spaces), not glyphs - a solid color
// rectangle renders identically everywhere (Kitty, Alacritty, GNOME
// Terminal, tmux, ...) with no font/glyph-tiling artifacts. Block-drawing
// characters (█/░) were tried first and looked inconsistent, most visibly
// in Kitty: different terminals hint/tile those glyphs slightly
// differently, which shows up as seams or uneven shading in a bar built
// out of them. A background-color rectangle has no glyph to render at all.
type rgb struct{ r, g, b uint8 }

var (
	barGreen = rgb{46, 160, 67}  // < 70% used
	barAmber = rgb{201, 144, 33} // 70-89% used
	barRed   = rgb{197, 62, 55}  // >= 90% used
	barTrack = rgb{88, 88, 88}   // unused portion of the bar
)

const colorReset = "\x1b[0m"

func bgSeq(c rgb) string { return fmt.Sprintf("\x1b[48;2;%d;%d;%dm", c.r, c.g, c.b) }
func fgSeq(c rgb) string { return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", c.r, c.g, c.b) }

func usageColor(pct float64) rgb {
	switch {
	case pct >= 90:
		return barRed
	case pct >= 70:
		return barAmber
	default:
		return barGreen
	}
}

// humanBytes formats a byte count as e.g. "1.82 GiB".
func humanBytes(n uint64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	f := float64(n)
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	if i == 0 {
		return strconv.FormatUint(n, 10) + " B"
	}
	return fmt.Sprintf("%.2f %s", f, units[i])
}

func padRight(s string, w int) string {
	n := len([]rune(s))
	if n >= w {
		return s
	}
	return s + strings.Repeat(" ", w-n)
}

func padLeft(s string, w int) string {
	n := len([]rune(s))
	if n >= w {
		return s
	}
	return strings.Repeat(" ", w-n) + s
}

// truncate shortens s to at most w runes, replacing the last one with an
// ellipsis if it had to cut anything.
func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= w {
		return s
	}
	if w == 1 {
		return string(r[:1])
	}
	return string(r[:w-1]) + "…"
}

// displayLabel is what identifies a device on screen: its mountpoint (what
// a user actually thinks of a mounted filesystem as - "/home", not
// "nvme0n1p2") when it has one, falling back to the bare device name for
// the rare case it doesn't (defensive only - loadDevices currently only
// ever returns mounted devices).
func displayLabel(d Device) string {
	if d.MountPoint != "" {
		return d.MountPoint
	}
	return d.Name
}

// formatRow renders one device as a single display line, fit to the given
// terminal width. It degrades progressively as width shrinks: first the
// bar narrows, then the label truncates, then (below a bare minimum) it
// falls back to just "label size".
func formatRow(d Device, width int) string {
	label := displayLabel(d)

	if width < 20 {
		l := label
		if d.IsPartition {
			l = " " + l
		}
		return truncate(l+" "+humanBytes(d.SizeBytes), width)
	}

	indent := ""
	if d.IsPartition {
		indent = "  "
	}
	namePlain := indent + label
	sizeStr := humanBytes(d.SizeBytes)

	nameW := 22
	sizeW := 11
	pctW := 5 // e.g. " 100%"
	const minBar = 4

	fixedNoBar := nameW + 1 + sizeW + 1 + 1 + pctW
	barW := width - fixedNoBar
	if barW < minBar {
		shrink := minBar - barW
		nameW -= shrink
		if nameW < 4 {
			nameW = 4
		}
		fixedNoBar = nameW + 1 + sizeW + 1 + 1 + pctW
		barW = width - fixedNoBar
	}
	showBar := d.HasUsage && barW >= minBar

	var sb strings.Builder
	sb.WriteString(padRight(truncate(namePlain, nameW), nameW))
	sb.WriteString(" ")
	sb.WriteString(padLeft(truncate(sizeStr, sizeW), sizeW))
	sb.WriteString(" ")

	switch {
	case showBar:
		filled := int(float64(barW)*d.UsedPct/100.0 + 0.5)
		if filled > barW {
			filled = barW
		}
		if filled < 0 {
			filled = 0
		}
		col := usageColor(d.UsedPct)
		sb.WriteString(bgSeq(col))
		sb.WriteString(strings.Repeat(" ", filled))
		sb.WriteString(bgSeq(barTrack))
		sb.WriteString(strings.Repeat(" ", barW-filled))
		sb.WriteString(colorReset)
		sb.WriteString(" ")
		sb.WriteString(fgSeq(col))
		sb.WriteString(padLeft(fmt.Sprintf("%.0f%%", d.UsedPct), pctW))
		sb.WriteString(colorReset)
	case d.HasUsage:
		col := usageColor(d.UsedPct)
		sb.WriteString(fgSeq(col))
		sb.WriteString(padLeft(fmt.Sprintf("%.0f%%", d.UsedPct), pctW))
		sb.WriteString(colorReset)
	}

	return sb.String()
}
