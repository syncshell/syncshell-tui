// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

func formatBytes(value int64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	divisor, exponent := int64(unit), 0
	for amount := value / unit; amount >= unit; amount /= unit {
		divisor *= unit
		exponent++
	}
	return fmt.Sprintf("%.1f %ciB", float64(value)/float64(divisor), "KMGTPE"[exponent])
}

const rateWidth = len("99.9 KiB/s")

// formatRate has at most three digits, so rateWidth is enough for every rate.
func formatRate(value int64) string { return formatShortly(value) + "/s" }

// formatShortly has at most three digits, for places that everybody looks at.
func formatShortly(value int64) string {
	number, unit := float64(value), 0
	for ; number >= 999.5; unit++ {
		number /= 1024
	}
	text := fmt.Sprintf("%.1f", number)
	if unit == 0 || number >= 99.95 {
		text = fmt.Sprintf("%.0f", number)
	}
	return text + " " + []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}[unit]
}

func formatTimestamp(value time.Time) string {
	if value.IsZero() {
		return "unknown"
	}
	return value.Local().Format("2006-01-02 15:04:05")
}

func sanitize(value string) string {
	return strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return ' '
		}
		return character
	}, value)
}

func truncate(value string, width int) string {
	return ansi.Truncate(value, width, "…")
}

func shortID(value string) string {
	if len(value) <= 12 {
		return sanitize(value)
	}
	return sanitize(value[:7] + "-" + value[len(value)-4:])
}

func titleCase(value string) string {
	if value == "" {
		return value
	}
	runes := []rune(value)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func visibleSlice[T any](items []T, selected, limit int) ([]T, int) {
	if limit <= 0 || len(items) <= limit {
		return items, 0
	}
	selected = max(0, min(selected, len(items)-1))
	start := max(0, selected-limit/2)
	end := min(len(items), start+limit)
	start = max(0, end-limit)
	return items[start:end], start
}

// wrappedLines breaks text between words, and inside one longer than width,
// such as a device ID.
func wrappedLines(text string, width int) []string {
	return strings.Split(ansi.Wrap(text, width, ""), "\n")
}
