// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package textdiff

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

func draw(rows []Row) string {
	var out []string
	for _, row := range rows {
		out = append(out, fmt.Sprintf("%d %s%s%s %d", row.LeftNumber, row.Left, []string{"=", "|", "<", ">"}[row.Kind], row.Right, row.RightNumber))
	}
	return strings.Join(out, "; ")
}

func TestCompare(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ left, right, want string }{
		{"", "", ""},
		{"a\n", "a\n", "1 a=a 1"},
		{"a\nb\nc\n", "a\nx\nc\n", "1 a=a 1; 2 b|x 2; 3 c=c 3"},
		{"a\nc\n", "a\nb\nc\n", "1 a=a 1; 0 >b 2; 2 c=c 3"},
		{"a\nb\nc\n", "c\n", "1 a< 0; 2 b< 0; 3 c=c 1"},
		{"", "a\n", "0 >a 1"},
		{"a\r\nb\r\n", "a\nb", "1 a=a 1; 2 b=b 2"},
	} {
		if got := draw(Compare(test.left, test.right)); got != test.want {
			t.Errorf("%q and %q: %s, want %s", test.left, test.right, got, test.want)
		}
	}
	if !Endings("a\r\n", "a\n") || !Endings("a", "a\n") || Endings("a\n", "b\n") {
		t.Error("line endings")
	}
	if IsText([]byte{'a', 0}) || IsText([]byte{0xff, 0xfe}) || !IsText([]byte("ü\n")) {
		t.Error("what is a text")
	}
}

// Whatever the texts are, each side comes out as it went in, and there are no
// more differences than a table of all possibilities finds.
func TestCompareKeepsBothTextsAndIsShort(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		text := func() []string {
			lines := make([]string, random.IntN(12))
			for i := range lines {
				lines[i] = string(rune('a' + random.IntN(4)))
			}
			return lines
		}
		a, b := text(), text()
		var left, right []string
		common := 0
		for _, row := range Compare(strings.Join(a, "\n"), strings.Join(b, "\n")) {
			if row.LeftNumber > 0 {
				left = append(left, row.Left)
			}
			if row.RightNumber > 0 {
				right = append(right, row.Right)
			}
			if (row.Kind == Same) != (row.LeftNumber > 0 && row.RightNumber > 0 && row.Left == row.Right) && row.Kind == Same {
				t.Fatalf("%q %q: %+v", a, b, row)
			}
			if row.Kind == Same {
				common++
			}
		}
		if strings.Join(left, "") != strings.Join(a, "") || strings.Join(right, "") != strings.Join(b, "") {
			t.Fatalf("%q and %q came out as %q and %q", a, b, left, right)
		}
		if want := longest(a, b); common != want {
			t.Fatalf("%q and %q: %d equal lines, want %d", a, b, common, want)
		}
	}
}

func longest(a, b []string) int {
	table := make([][]int, len(a)+1)
	for i := range table {
		table[i] = make([]int, len(b)+1)
	}
	for i := range a {
		for j := range b {
			table[i+1][j+1] = max(table[i][j+1], table[i+1][j])
			if a[i] == b[j] {
				table[i+1][j+1] = table[i][j] + 1
			}
		}
	}
	return table[len(a)][len(b)]
}

func TestVeryDifferentTextsEndSoon(t *testing.T) {
	t.Parallel()
	var a, b strings.Builder
	for i := range 40000 {
		fmt.Fprintf(&a, "left %d\n", i)
		fmt.Fprintf(&b, "right %d\n", i)
	}
	start := time.Now()
	if rows := Compare(a.String(), b.String()); len(rows) != 40000 {
		t.Errorf("%d rows", len(rows))
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("it took %v", took)
	}
}

func TestStartOfAFileCanEndInALetter(t *testing.T) {
	t.Parallel()
	for start, want := range map[string]bool{
		"": true, "plan": true, "Gr\xc3": true, "Gr\xc3\xbc": true, "5 \xe2\x82": true, "\xc3": true,
		"\x00": false, "\x00\x01": false, "\xff": false, "a\x00b": false, "\x89PNG": false, "\xbc\xbc": false,
	} {
		if got := StartsAsText([]byte(start)); got != want {
			t.Errorf("%q: %t, want %t", start, got, want)
		}
	}
}
