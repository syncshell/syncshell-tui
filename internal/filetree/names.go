// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package filetree

import (
	"cmp"
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/syncshell/syncshell-tui/internal/conflicts"
)

// Place is one shared folder on this disk.
type Place struct{ ID, Root string }

// Hit is one file, with its path inside the folder.
type Hit struct {
	Folder string
	Path   string
	score  int
}

// Index holds the names of all files that take part in syncing. It reads the
// disk, because Syncthing needs seconds to list one large folder.
type Index struct {
	folders     []Place
	directories []directory
}

// directory keeps its names in one string: a million of them as single strings
// would take twice the memory.
type directory struct {
	folder int
	path   string // "" is the folder itself
	names  string // each one ends with a zero byte
}

// Update returns an index of these folders. It walks only those that changed
// and takes the others from the old one.
func (old *Index) Update(ctx context.Context, folders []Place, changed func(id string) bool) *Index {
	index := &Index{folders: folders}
	roots, numbers := map[string]bool{}, map[string]int{}
	for number, folder := range folders {
		roots[filepath.Clean(folder.Root)] = true
		if !changed(folder.ID) {
			numbers[folder.ID] = number
		}
	}
	for _, one := range old.directories {
		if number, kept := numbers[old.folders[one.folder].ID]; kept {
			one.folder = number
			index.directories = append(index.directories, one)
		}
	}
	var mu sync.Mutex
	var wait sync.WaitGroup
	slots := make(chan struct{}, 16)
	var visit func(folder int, path string, patterns Patterns)
	visit = func(folder int, within string, patterns Patterns) {
		here := filepath.Join(folders[folder].Root, filepath.FromSlash(within))
		entries, err := os.ReadDir(here)
		if err != nil || ctx.Err() != nil {
			return
		}
		var names strings.Builder
		for _, entry := range entries {
			name := path.Join(within, entry.Name())
			ignored := patterns.Ignore(name)
			if Internal(entry.Name()) || ignored && (!entry.IsDir() || !patterns.exceptions()) {
				continue
			}
			if !entry.IsDir() {
				names.WriteString(entry.Name())
				names.WriteByte(0)
				continue
			}
			if roots[filepath.Join(here, entry.Name())] {
				continue // a shared folder of its own
			}
			select {
			case slots <- struct{}{}:
				wait.Go(func() {
					visit(folder, name, patterns)
					<-slots
				})
			default:
				visit(folder, name, patterns)
			}
		}
		if names.Len() > 0 {
			mu.Lock()
			index.directories = append(index.directories, directory{folder, within, names.String()})
			mu.Unlock()
		}
	}
	for number, folder := range folders {
		if changed(folder.ID) {
			visit(number, "", ReadPatterns(folder.Root))
		}
	}
	wait.Wait()
	return index
}

// each calls do for every file, from several goroutines; worker tells which.
func (index *Index) each(do func(worker int, folder, directory, name string)) (workers int) {
	const count = 8
	var wait sync.WaitGroup
	for worker := range count {
		wait.Go(func() {
			for number := worker; number < len(index.directories); number += count {
				one := index.directories[number]
				for rest := one.names; rest != ""; {
					name, after, _ := strings.Cut(rest, "\x00")
					do(worker, index.folders[one.folder].ID, one.path, name)
					rest = after
				}
			}
		})
	}
	wait.Wait()
	return count
}

// Search returns the best matches, in one folder or, with "", in all.
func (index *Index) Search(text, folder string, limit int) []Hit {
	words := strings.Fields(strings.ToLower(text))
	if len(words) == 0 {
		return []Hit{}
	}
	found := make([][]Hit, 8)
	best := func(hits []Hit) []Hit {
		slices.SortFunc(hits, func(a, b Hit) int {
			return cmp.Or(b.score-a.score, len(a.Path)-len(b.Path), cmp.Compare(a.Path, b.Path))
		})
		return hits[:min(limit, len(hits))]
	}
	var lowered [8]struct{ directory, lower string } // it changes far less often than the name
	index.each(func(worker int, id, directory, name string) {
		if folder != "" && id != folder {
			return
		}
		if last := &lowered[worker]; last.directory != directory {
			last.directory, last.lower = directory, strings.ToLower(directory)
		}
		score := match(words, lowered[worker].lower, strings.ToLower(name))
		if score == 0 {
			return
		}
		found[worker] = append(found[worker], Hit{id, path.Join(directory, name), score})
		if len(found[worker]) > 20*limit {
			found[worker] = best(found[worker])
		}
	})
	return append([]Hit{}, best(slices.Concat(found...))...) // never null
}

// Conflicts returns the paths of all conflict copies, for each folder.
func (index *Index) Conflicts() map[string][]string {
	found := make(map[string][]string, len(index.folders))
	for _, folder := range index.folders {
		found[folder.ID] = nil // looked at, even without any
	}
	var mu sync.Mutex
	index.each(func(_ int, folder, directory, name string) {
		if strings.Contains(name, ".sync-conflict-") && conflicts.OriginalPath(name) != "" {
			mu.Lock()
			found[folder] = append(found[folder], path.Join(directory, name))
			mu.Unlock()
		}
	})
	return found
}

// match is 0 if a word is missing. The name counts more than the directories,
// and letters in one piece count more than letters with gaps.
func match(words []string, directory, name string) (score int) {
	for _, word := range words {
		at := strings.Index(name, word)
		switch {
		case at == 0:
			score += 400
		case at > 0 && strings.ContainsRune(" -_./", rune(name[at-1])):
			score += 300
		case at > 0:
			score += 200
		case strings.Contains(directory, word), strings.Contains(word, "/") && strings.Contains(directory+"/"+name, word):
			score += 100
		default:
			gaps := Gaps(word, name)
			if len(words) > 1 || gaps == 0 || gaps > 4*len(word) { // too far apart is chance
				return 0
			}
			score += max(1, 60-gaps)
		}
	}
	return score
}

// Gaps returns over how many bytes the letters of word are spread in text, or 0
// if they are not all there in this order.
func Gaps(word, text string) int {
	start, at := -1, 0
	for _, letter := range word {
		next := strings.IndexRune(text[at:], letter)
		if next < 0 {
			return 0
		}
		if start < 0 {
			start = at + next
		}
		at += next + len(string(letter))
	}
	return at - start
}
