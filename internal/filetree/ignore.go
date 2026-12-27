// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package filetree

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// rule is a line of a .stignore, or several in a row that say the same.
type rule struct {
	keep  bool
	names map[string]bool // plain names without a slash, which are most lines
	match *regexp.Regexp
}

// Patterns are the ignore patterns of one folder.
type Patterns []rule

// ReadPatterns reads them as Syncthing's lib/ignore does: the first line that
// matches decides, and it covers everything below a directory. If they make no
// sense, nothing is ignored.
func ReadPatterns(root string) Patterns {
	return ParsePatterns(read(root, ".stignore", map[string]bool{}))
}

// ParsePatterns understands the lines of a .stignore whose includes are already
// in place.
func ParsePatterns(lines []string) Patterns {
	lines = slices.DeleteFunc(slices.Clone(lines), func(line string) bool {
		return strings.TrimSpace(line) == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "#")
	})
	var rules Patterns
	for at := 0; at < len(lines); {
		one := rule{names: map[string]bool{}}
		var patterns []string
		one.keep = strings.HasPrefix(withoutFlags(lines[at]), "!")
		for ; at < len(lines) && strings.HasPrefix(withoutFlags(lines[at]), "!") == one.keep; at++ {
			pattern := strings.TrimPrefix(withoutFlags(lines[at]), "!")
			fold := runtime.GOOS == "windows" || runtime.GOOS == "darwin" || strings.Contains(lines[at], "(?i)")
			pattern = withoutFlags(pattern)
			if strings.HasSuffix(pattern, "/") {
				pattern += "**" // only what is inside
			}
			if !fold && !strings.ContainsAny(pattern, `/*?[]{}\`) {
				one.names[pattern] = true
				continue
			}
			expression := expression(pattern)
			if fold {
				expression = "(?i:" + expression + ")"
			}
			patterns = append(patterns, expression)
		}
		if len(patterns) > 0 {
			match, err := regexp.Compile("^(?:" + strings.Join(patterns, "|") + ")(?:/|$)")
			if err != nil {
				return nil
			}
			one.match = match
		}
		rules = append(rules, one)
	}
	return rules
}

// Ignore tells whether a path stays out of syncing.
func (rules Patterns) Ignore(path string) bool {
	for _, one := range rules {
		if one.match != nil && one.match.MatchString(path) {
			return !one.keep
		}
		for rest := path; len(one.names) > 0 && rest != ""; {
			name, after, _ := strings.Cut(rest, "/")
			if one.names[name] {
				return !one.keep
			}
			rest = after
		}
	}
	return false
}

// exceptions tells whether something in an ignored directory can still take
// part, so that one has to look into it.
func (rules Patterns) exceptions() bool {
	return slices.ContainsFunc(rules, func(one rule) bool { return one.keep })
}

// read returns the patterns of a file and of those it includes.
func read(root, name string, seen map[string]bool) (lines []string) {
	source, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil || seen[name] {
		return nil
	}
	seen[name] = true
	for line := range strings.Lines(string(source)) {
		line = strings.TrimSpace(line)
		if included, ok := strings.CutPrefix(line, "#include "); ok {
			lines = append(lines, read(root, path.Join(path.Dir(name), strings.TrimSpace(included)), seen)...)
		} else if line != "" && !strings.HasPrefix(line, "//") && !strings.HasPrefix(line, "#escape") {
			lines = append(lines, line)
		}
	}
	return lines
}

func withoutFlags(line string) string {
	for {
		short := strings.TrimPrefix(strings.TrimPrefix(line, "(?i)"), "(?d)")
		if short == line {
			return line
		}
		line = short
	}
}

// expression translates a pattern: "*" and "?" stay inside a name, "**" does
// not. Without a slash in front, it matches at any depth.
func expression(pattern string) string {
	var out strings.Builder
	if rooted, ok := strings.CutPrefix(pattern, "/"); ok {
		pattern = rooted
	} else {
		pattern = strings.TrimPrefix(pattern, "**/")
		out.WriteString("(?:.*/)?")
	}
	braces, letters := 0, []rune(pattern)
	for at := 0; at < len(letters); at++ {
		switch letter := letters[at]; letter {
		case '*':
			if at+1 < len(letters) && letters[at+1] == '*' {
				at++
				out.WriteString(".*")
			} else {
				out.WriteString("[^/]*")
			}
		case '?':
			out.WriteString("[^/]")
		case '\\':
			if at++; at < len(letters) {
				out.WriteString(regexp.QuoteMeta(string(letters[at])))
			}
		case '[':
			out.WriteRune('[')
			if at+1 < len(letters) && letters[at+1] == '!' {
				at++
				out.WriteRune('^')
			}
		case ']':
			out.WriteRune(']')
		case '{':
			braces++
			out.WriteString("(?:")
		case '}':
			braces--
			out.WriteString(")")
		case ',':
			if braces > 0 {
				out.WriteRune('|')
			} else {
				out.WriteRune(',')
			}
		case '-':
			out.WriteRune('-')
		default:
			out.WriteString(regexp.QuoteMeta(string(letter)))
		}
	}
	return out.String()
}
