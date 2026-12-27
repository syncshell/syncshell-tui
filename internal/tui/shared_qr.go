// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"strings"

	"rsc.io/qr"
)

// qrQuiet is the white border that a camera needs to find the code.
const qrQuiet = 2

// qrLines draws a text as a QR code, two rows of points in each line.
func qrLines(text string) []string {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return nil
	}
	var lines []string
	size := code.Size + 2*qrQuiet
	for y := 0; y < size; y += 2 {
		var line strings.Builder
		for x := range size {
			white := func(y int) bool { return y < size && !code.Black(x-qrQuiet, y-qrQuiet) }
			switch upper, lower := white(y), white(y+1); {
			case upper && lower:
				line.WriteString("█")
			case upper:
				line.WriteString("▀")
			case lower:
				line.WriteString("▄")
			default:
				line.WriteString(" ")
			}
		}
		style := qrStyle
		if y+1 == size {
			style = style.UnsetBackground() // half a line is left over
		}
		lines = append(lines, style.Render(line.String()))
	}
	return lines
}
