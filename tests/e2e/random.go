//go:build e2e

package main

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// questions are what the TUI asks before it removes or overwrites something,
// and the request that a yes allows. One that ends with a slash goes on with the
// ID of what the question named.
var questions = map[*regexp.Regexp]string{
	regexp.MustCompile(`Remove folder (.+)\?`):             "DELETE /rest/config/folders/",
	regexp.MustCompile(`Remove device (.+)\?`):             "DELETE /rest/config/devices/",
	regexp.MustCompile(`Override changes for (\S+)\?`):     "POST /rest/db/override",
	regexp.MustCompile(`Revert local changes for (\S+)\?`): "POST /rest/db/revert",
	regexp.MustCompile(`Restart Syncthing\?`):              "POST /rest/system/restart",
	regexp.MustCompile(`Shutdown Syncthing\?`):             "POST /rest/system/shutdown",
	regexp.MustCompile(`Restore \d+ selected files`):       "POST /rest/folder/versions",
}

// useAtRandom presses keys for a while and checks the rules of
// verification/README.md that can be seen from outside: nothing dangerous
// without a yes, the configuration changes only by the TUI's own requests, no
// broken text, and the main view is there again at the end. The keys go to
// random.keys.
func useAtRandom(t *term, w *world, duration time.Duration, runDir string) error {
	random := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 0))
	before, err := w.config()
	if err != nil {
		return err
	}
	var pressed []string
	defer func() {
		_ = os.WriteFile(filepath.Join(runDir, "random.keys"), []byte(strings.Join(pressed, "\n")+"\n"), 0o644)
	}()
	first := len(w.writes())
	seen, allowed := first, []string{}
	press := func(key string) error {
		screen := t.text()
		if key == "y" {
			for question, request := range questions {
				if named := question.FindStringSubmatch(screen); named != nil {
					if strings.HasSuffix(request, "/") {
						request += w.idOf(named[1])
					}
					allowed = append(allowed, request)
				}
			}
		}
		pressed = append(pressed, key)
		if err := t.key(key); err != nil {
			return fmt.Errorf("the TUI has ended: %w", err)
		}
		for _, broken := range []string{"<nil>", "%!", "map[", "panic", "goroutine"} {
			if strings.Contains(t.text(), broken) {
				return fmt.Errorf("the screen shows %q", broken)
			}
		}
		writes := w.writes()
		for _, write := range writes[seen:] {
			for _, request := range questions {
				if !strings.HasPrefix(write, request) {
					continue
				}
				yes := slices.Index(allowed, write)
				if yes < 0 {
					return fmt.Errorf("%s without a yes; said yes to %q", write, allowed)
				}
				allowed = slices.Delete(allowed, yes, yes+1) // one yes, one request
			}
		}
		seen = len(writes)
		return nil
	}
	for end := time.Now().Add(duration); time.Now().Before(end); {
		for _, key := range randomKeys(random, t.text()) {
			if err := press(key); err != nil {
				return err
			}
		}
	}
	for range 6 { // out of every view; y gives up a changed form
		if err := press("esc"); err != nil {
			return err
		}
		if strings.Contains(t.text(), "Discard") {
			if err := press("y"); err != nil {
				return err
			}
		}
	}
	if err := errors.Join(press("1"), t.waitText(`\d/\d devices|PAUSED|NO OTHER DEVICES|NO FOLDERS`, expectTimeout), t.waitText("OVERVIEW", expectTimeout)); err != nil {
		return err
	}
	after, err := w.config()
	if err != nil {
		return err
	}
	return onlyByRequests(configChanges(before, after), w.writes()[first:])
}

// idOf finds the folder or device that a question calls by its name.
func (w *world) idOf(name string) string {
	config, err := w.config()
	if err != nil {
		return "unknown"
	}
	for section, key := range map[string]string{"folders": "id", "devices": "deviceID"} {
		for id, item := range byKey(config[section], key) {
			fields, _ := item.(map[string]any)
			if id == name || fields["label"] == name || fields["name"] == name {
				return id
			}
		}
	}
	return "unknown"
}

// randomKeys picks a key that means something on this screen, or in a menu the
// way to any entry. Forms with the connection's own settings are never saved,
// and Syncthing is not shut down: both would end the use early.
func randomKeys(random *rand.Rand, screen string) []string {
	likely := "a a a ctrl+p ctrl+p j k h l enter esc tab 1 1 1 2 3 p s r ?"
	switch {
	case strings.Contains(screen, "Shutdown Syncthing?"):
		return []string{"n"}
	case strings.Contains(screen, "Discard"):
		likely = "y n"
	case asks(screen):
		likely = "y y n esc"
	case strings.Contains(screen, "GUI │") || strings.Contains(screen, "│ GUI") ||
		strings.Contains(screen, "Advanced Configuration"): // which shows only the tabs beside the open one
		likely = "j k h l enter enter x esc esc"
	case strings.Contains(screen, "[ctrl-s] save"):
		likely = "j j k h l enter enter esc x 1 backspace ctrl+s ctrl+s"
	case strings.Contains(screen, "Enter choose"):
		return append(slices.Repeat([]string{"j"}, random.IntN(20)), "enter")
	case strings.Contains(screen, "Restore versions"):
		likely = "j k l space enter enter N O X esc"
	}
	keys := strings.Fields(likely)
	return []string{keys[random.IntN(len(keys))]}
}

func asks(screen string) bool {
	for question := range questions {
		if question.MatchString(screen) {
			return true
		}
	}
	return false
}

// onlyByRequests names a change that no recorded request can have made.
func onlyByRequests(changes, writes []string) error {
	for _, change := range changes {
		section, rest, _ := strings.Cut(strings.TrimLeft(change, "+-~"), " ")
		paths := []string{"/rest/config", "/rest/config/" + section}
		id, _, _ := strings.Cut(rest, " ")
		switch section {
		case "folder":
			// Removing a device also takes it out of the folders.
			paths = append(paths, "/rest/config/folders/"+id, "DELETE /rest/config/devices/")
		case "device":
			paths = append(paths, "/rest/config/devices/"+id)
		case "defaults":
			paths = append(paths, "/rest/config/defaults/")
		}
		if section == "folder" || section == "device" { // pause or resume all
			paths = append(paths, "PUT /rest/config/"+section+"s")
		}
		if strings.HasPrefix(change, "+") { // an add names no ID
			paths = append(paths, "/rest/config/"+section+"s")
		}
		if !slices.ContainsFunc(writes, func(write string) bool {
			return slices.ContainsFunc(paths, func(path string) bool {
				return write == path || strings.HasSuffix(write, " "+path) || strings.HasSuffix(path, "/") && strings.Contains(write, path)
			})
		}) {
			return fmt.Errorf("%s, but no request did that: %q", change, writes)
		}
	}
	return nil
}
