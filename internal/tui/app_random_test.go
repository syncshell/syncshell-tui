// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/localfiles"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

var useFor = flag.Duration("use", 0, "how long TestRandomUse uses the TUI at random")

// TestRandomUse uses the TUI at random: keys, clicks, sizes, pastes, changes
// made elsewhere, and answers of Syncthing in any order, some of them errors.
// After every step it checks the rules of verification/README.md.
//
//	go test -run TestRandomUse ./internal/tui -use 1m
//
// It shortens what it finds and keeps it in testdata/random, where every later
// run repeats it.
func TestRandomUse(t *testing.T) {
	kept, err := filepath.Glob("testdata/random/*.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range kept {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if use := replay(t, parseSteps(t, string(text))); use.problem != "" {
				t.Error(use.report())
			}
		})
	}
	if *useFor == 0 {
		return
	}
	end := time.Now().Add(*useFor)
	var sessions, steps atomic.Int64
	used := &chosen{times: map[string]int{}}
	t.Cleanup(func() { t.Logf("%d sessions, %d steps", sessions.Load(), steps.Load()) })
	for worker := range runtime.GOMAXPROCS(0) {
		t.Run(fmt.Sprintf("worker %d", worker), func(t *testing.T) {
			t.Parallel()
			for time.Now().Before(end) {
				seed := uint64(sessions.Add(1))
				use := explore(t, rand.New(rand.NewPCG(seed, uint64(end.UnixNano()))), used)
				steps.Add(int64(len(use.steps)))
				if use.problem == "" {
					continue
				}
				use = shorten(t, use)
				text := use.text()
				path := fmt.Sprintf("testdata/random/%.8x.txt", sha256.Sum256([]byte(text)))
				if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o644)); err != nil {
					t.Error(err)
				}
				t.Fatalf("%s\nkept in %s", use.report(), path)
			}
		})
	}
}

// step is one thing that happens, as it stands in testdata/random.
type step struct {
	what string // key, answer, fail, click, size, paste, elsewhere, event, wait
	key  string
	a, b int
}

func (s step) String() string {
	if s.what == "key" {
		return "key " + s.key
	}
	return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%s %d %d", s.what, s.a, s.b), " 0"), " 0")
}

func parseSteps(t *testing.T, text string) []step {
	t.Helper()
	var steps []step
	for line := range strings.Lines(text) {
		what, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		one := step{what: what}
		if what == "key" {
			one.key = rest
		} else {
			_, _ = fmt.Sscan(rest, &one.a, &one.b) // left out means 0
		}
		if what != "" && what != "#" {
			steps = append(steps, one)
		}
	}
	return steps
}

var namedKeys = map[string]tea.KeyPressMsg{
	"enter": {Code: tea.KeyEnter}, "esc": {Code: tea.KeyEscape}, "tab": {Code: tea.KeyTab},
	"shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift}, "backspace": {Code: tea.KeyBackspace},
	"up": {Code: tea.KeyUp}, "down": {Code: tea.KeyDown}, "space": {Code: tea.KeySpace, Text: " "},
	"ctrl+p": {Code: 'p', Mod: tea.ModCtrl}, "ctrl+s": {Code: 's', Mod: tea.ModCtrl}, "ctrl+c": {Code: 'c', Mod: tea.ModCtrl},
}

// replay does the steps again; steps that no longer fit do nothing.
func replay(t *testing.T, steps []step) *randomUse {
	t.Helper()
	return session(t, func(u *randomUse) {
		for _, one := range steps {
			u.do(one)
		}
	})
}

// explore does up to 120 random steps, mostly such that do something here.
func explore(t *testing.T, random *rand.Rand, used *chosen) *randomUse {
	t.Helper()
	return session(t, func(u *randomUse) {
		u.chosen = used
		for range 20 + random.IntN(100) {
			u.do(u.anyStep(random))
		}
	})
}

// session starts the TUI with simulated time, uses it and leaves it.
func session(t *testing.T, use func(*randomUse)) (u *randomUse) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		u = newRandomUse(t)
		defer func() {
			switch problem := recover().(type) {
			case nil, brokenRule:
			default:
				u.problem = fmt.Sprintf("crash: %v", problem)
			}
			defer func() { _ = recover() }() // a broken model may not draw either
			u.screen = ansi.Strip(u.m.View().Content)
		}()
		use(u)
		if !u.m.quitting {
			u.leave()
		}
	})
	return u
}

// shorten leaves out steps as long as the same rule still breaks.
func shorten(t *testing.T, broken *randomUse) *randomUse {
	t.Helper()
	rule := func(u *randomUse) string { name, _, _ := strings.Cut(u.problem, ":"); return name }
	for size := len(broken.steps) / 2; size > 0; {
		smaller := false
		for at := 0; at+size <= len(broken.steps); {
			less := replay(t, slices.Delete(slices.Clone(broken.steps), at, at+size))
			if rule(less) == rule(broken) {
				broken, smaller = less, true
			} else {
				at += size
			}
		}
		if !smaller || size > 1 {
			size /= 2
		}
	}
	return broken
}

type randomUse struct {
	t       *testing.T
	client  *fakeClient
	m       Model
	due     []tea.Cmd         // requests and timers whose answer has not come
	allowed []string          // what the user has said yes to
	asks    map[string]string // the open question and what a yes to it changes
	renamed int               // changes made elsewhere
	newest  map[string]string // the last of them, by the write that could undo it
	formSaw int               // changes that the open form was read after
	good    bool              // the last read or poll worked
	idle    bool              // nobody uses it any more, only the end counts
	steps   []step
	planned []step // the way to an entry of a menu
	chosen  *chosen
	problem string // the rule that broke
	screen  string // when it did
}

type brokenRule struct{}

func newRandomUse(t *testing.T) *randomUse {
	client := &fakeClient{
		configDocument: json.RawMessage(`{
			"folders":[
				{"id":"docs","label":"Docs","path":"/data/docs","type":"sendonly","devices":[{"deviceID":"LOCAL"},{"deviceID":"REMOTE"}],
					"versioning":{"type":"trashcan","params":{"cleanoutDays":"0"}}},
				{"id":"music","label":"Music","path":"/data/music","type":"receiveonly","devices":[{"deviceID":"LOCAL"}],
					"versioning":{"type":"simple","params":{"keep":"5"}}}],
			"devices":[{"deviceID":"LOCAL","name":"here"},{"deviceID":"REMOTE","name":"laptop"}],
			"options":{"unackedNotificationIDs":["authenticationUserAndPassword","crAutoEnabled","fsWatcherNotification"],
				"minHomeDiskFree":{"value":1,"unit":"%"},"urAccepted":0,"urSeen":0},
			"gui":{"address":"127.0.0.1:8384","apiKey":"key"},
			"ldap":{"address":"","bindDN":"cn=%s"},
			"defaults":{"folder":{"id":"","path":"~","devices":[]},"device":{"deviceID":"","name":""},"ignores":{"lines":[]}}}`),
		quiet:    eventPollSeconds * time.Second,
		defaults: json.RawMessage(`{"id":"","label":"","path":"~","devices":[]}`),
		ignores:  []string{"*.tmp"},
		versions: syncthing.Versions{
			"a.txt": {{VersionTime: time.Unix(10, 0)}, {VersionTime: time.Unix(20, 0)}}, "b.txt": {{VersionTime: time.Unix(5, 0)}},
		},
		tree: map[string][]syncthing.BrowseEntry{
			"":     {{Name: "work", Type: aDirectory}, {Name: "a.txt", Type: aFile, Size: 5}, {Name: "x.tmp", Type: aFile}},
			"work": {{Name: "plan.txt", Type: aFile, Size: 3000}, {Name: "evil\x1b[2J\n.txt", Type: aFile}},
		},
		needed:  []syncthing.FileItem{{Name: "work/new.txt", Type: aFile, Size: 7}, {Name: "a.txt", Deleted: true}},
		files:   map[string]syncthing.FileInfo{"a.txt": {Local: &syncthing.IndexFile{Name: "a.txt", Size: 5}}},
		ignored: syncthing.IgnoredEntries{Devices: []syncthing.IgnoredDevice{{DeviceID: "OLD", Name: "old"}}},
		snapshot: syncthing.Snapshot{
			System:         syncthing.SystemStatus{MyID: "LOCAL", StartTime: time.Now().Add(-time.Hour), URVersionMax: 3},
			FolderStatus:   map[string]syncthing.FolderStatus{"docs": {State: "idle", NeedTotalItems: 2}, "music": {State: "idle", ReceiveOnlyTotalItems: 1}},
			Connections:    syncthing.Connections{Total: syncthing.ConnectionTotals{At: time.Unix(5, 0)}},
			PendingDevices: map[string]syncthing.PendingDevice{"NEWDEV": {Name: "new"}},
			PendingFolders: map[string]syncthing.PendingFolder{"offer": {OfferedBy: map[string]syncthing.FolderOffer{"REMOTE": {Label: "Offer"}}}},
			Errors:         []syncthing.SystemError{{When: time.Unix(5, 0), Message: "disk full"}}, RestartRequired: true,
		},
	}
	u := &randomUse{t: t, client: client, m: New(t.Context(), client, Options{Intro: true}), newest: map[string]string{}}
	u.request(u.m.Init())
	u.update(tea.WindowSizeMsg{Width: 120, Height: 36})
	for u.m.updatedAt.IsZero() || u.m.loading {
		u.answer(0, 0)
	}
	// What the disk and an earlier search would tell.
	u.m.host = localfiles.Capabilities{Restore: true, Open: true}
	u.m.conflicts.loaded, u.m.screen.current = true, false
	u.m.conflicts.groups = []conflictdomain.Group{{ID: "notes", FolderID: "docs", FolderName: "Docs", Root: "/data/docs", Path: "notes.txt",
		Copies: []conflictdomain.File{{Path: "notes.copy.txt", Name: "notes.copy.txt", Available: true}}}}
	u.m.keepConflictSelection()
	return u
}

// chosen counts the menu entries used in a run, so that none is left out.
type chosen struct {
	mu    sync.Mutex
	times map[string]int
}

func (c *chosen) rarest(random *rand.Rand, entries []actionEntry) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	best := random.IntN(len(entries))
	for index, entry := range entries {
		if c.times[entry.label] < c.times[entries[best].label] {
			best = index
		}
	}
	c.times[entries[best].label]++
	return best
}

// anyStep picks a step, most often a key that means something in this view.
func (u *randomUse) anyStep(random *rand.Rand) step {
	if len(u.planned) > 0 {
		one := u.planned[0]
		u.planned = u.planned[1:]
		return one
	}
	// What is open changes elsewhere more often than by chance.
	if editor := u.m.editor(); editor != nil && random.IntN(25) == 0 {
		what := 0
		if editor.fullConfig() {
			what = 3
		} else if editor.section == syncthing.SectionLDAP {
			what = 4
		}
		return step{what: "elsewhere", a: what}
	}
	if u.m.versions() != nil && random.IntN(12) == 0 {
		return step{what: "elsewhere", a: 1 + random.IntN(2)}
	}
	switch n := random.IntN(100); {
	case n < 22 && len(u.due) > 0:
		return step{what: "answer", a: random.IntN(len(u.due))}
	case n < 27 && len(u.due) > 0:
		return step{what: "fail", a: random.IntN(len(u.due)), b: 1 + random.IntN(4)}
	case n < 33:
		return step{what: "click", a: random.IntN(u.m.width), b: random.IntN(u.m.height)}
	case n < 35:
		return step{what: "size", a: random.IntN(len(randomSizes))}
	case n < 36:
		return step{what: "paste"}
	case n < 38:
		return step{what: "elsewhere", a: random.IntN(6)}
	case n < 40:
		return step{what: "event", a: random.IntN(len(randomEvents))}
	case n < 41:
		return step{what: "wait", a: random.IntN(200)}
	case n < 46:
		every := strings.Fields("a c e f g h j k l n o p q r s t u y G N O S X 1 2 3 / ? [ ] space tab backspace up down ctrl+c ctrl+p ctrl+s enter esc")
		return step{what: "key", key: every[random.IntN(len(every))]}
	}
	if menu, ok := u.m.task.(*actionMenu); ok {
		for range u.chosen.rarest(random, menu.entries) {
			u.planned = append(u.planned, step{what: "key", key: "j"})
		}
		u.planned = append(u.planned, step{what: "key", key: "enter"}, step{what: "answer"}, step{what: "answer"})
		return u.anyStep(random)
	}
	keys := "a a ctrl+p ctrl+p p s 1 2 3 3 tab j j k h l l o o ] enter r / ? S"
	switch u.m.task.(type) {
	case *confirmState:
		keys = "y y n"
	case *editorState:
		keys = "j j k h l enter enter esc x 1 backspace ctrl+s ctrl+s y n"
	case *versionsState:
		keys = "j j k l h space space enter enter N O X / f t r r esc"
		if u.m.versions().confirm {
			keys = "y y y n esc"
		} else if len(u.m.versions().selection) > 0 {
			keys = "enter enter enter j l h X r esc"
		}
	case helpTask:
		keys = "j esc"
	case *itemsState, *viewerState, *ignoredState:
		keys = "j k h l p u enter r esc"
	}
	likely := strings.Fields(keys)
	return step{what: "key", key: likely[random.IntN(len(likely))]}
}

var (
	randomSizes  = [][2]int{{60, 16}, {80, 24}, {100, 30}, {160, 45}, {50, 10}, {64, 30}, {48, 40}}
	randomEvents = []string{"ConfigSaved", "PendingFoldersChanged", "StateChanged"}
)

func (u *randomUse) do(one step) {
	if u.m.quitting {
		return
	}
	u.steps = append(u.steps, one)
	switch one.what {
	case "key":
		u.press(one.key)
	case "answer":
		u.answer(one.a, 0)
	case "fail":
		u.answer(one.a, one.b)
	case "click":
		u.update(tea.MouseClickMsg{X: one.a, Y: one.b, Button: tea.MouseLeft})
	case "size":
		size := randomSizes[one.a%len(randomSizes)]
		u.update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
	case "paste":
		u.update(tea.PasteMsg{Content: "ctrl+s\npasted"})
	case "elsewhere":
		switch one.a {
		case 1: // Syncthing cleans up old versions
			delete(u.client.versions, slices.Max(append(slices.Collect(maps.Keys(u.client.versions)), "")))
			return
		case 2:
			u.client.failures = syncthing.RestoreFailures{"a.txt": "permission denied"}
			return
		}
		u.renamed++
		value := fmt.Sprintf("elsewhere %d", u.renamed)
		switch one.a {
		case 3:
			u.newest["patch options"] = value
			u.client.editSection("options", func(config map[string]any, name string) {
				config[name].(map[string]any)["minHomeDiskFree"] = map[string]any{"value": 100 + u.renamed, "unit": value}
			})
		case 4:
			u.newest["replace ldap"] = value
			u.client.editSection("ldap", func(config map[string]any, name string) { config[name].(map[string]any)["address"] = value })
		case 5:
			u.client.stuck = true
		default:
			u.newest["patch folder/docs"] = value
			u.client.editItem(syncthing.ResourceFolder, "docs", func(folder map[string]any) { folder["label"] = value })
		}
	case "event":
		u.client.events = []syncthing.Event{{ID: u.m.snapshot.Cursor + 1, Type: randomEvents[one.a%len(randomEvents)], Data: u.client.configDocument}}
	case "wait":
		time.Sleep(time.Duration(one.a) * time.Second)
	default:
		u.t.Fatalf("unknown step %q", one.what)
	}
}

func (u *randomUse) press(name string) {
	key, named := namedKeys[name]
	if !named {
		key = keyPress([]rune(name)[0])
	}
	before := u.m
	if name == "y" {
		u.allow()
	}
	u.update(key)
	if u.m.quitting && (before.editor() != nil && before.editor().saving ||
		before.versions() != nil && before.versions().restoring || before.operation == conflictRestore) {
		u.fail("R6: %s quit in the middle of a save or restore", name)
	}
}

// allow notes the change that the question on the screen stands for.
func (u *randomUse) allow() {
	if versions := u.m.versions(); versions != nil && versions.confirm {
		picked, _ := json.Marshal(versions.selection)
		u.allowed = append(u.allowed, "restore "+versions.folderID+" "+string(picked))
	}
	if question := u.m.confirm(); question != nil && !question.busy {
		u.allowed = append(u.allowed, u.asks[question.title])
	}
}

// questions are the changes by the question that asks for them, in the words
// of the screen. A name can change while the question is open.
func questions(config syncthing.Config) map[string]string {
	asks := map[string]string{"Restart Syncthing?": "restart", "Shutdown Syncthing?": "shutdown"}
	for _, folder := range config.Folders {
		asks["Remove folder "+folderName(folder)+"?"] = "delete folder/" + folder.ID
		asks["Override changes for "+folder.ID+"?"] = "override " + folder.ID
		asks["Revert local changes for "+folder.ID+"?"] = "revert " + folder.ID
	}
	for _, device := range config.Devices {
		asks["Remove device "+device.Name+"?"] = "delete device/" + device.DeviceID
	}
	return asks
}

// update hands one message to the TUI and checks what must hold after each.
func (u *randomUse) update(message tea.Msg) {
	before, question := u.m, openQuestion(u.m)
	next, command := u.m.Update(message)
	u.m = next.(Model)
	u.request(command)
	if before.confirm() == nil && u.m.confirm() != nil {
		u.asks = questions(u.m.snapshot.Config)
	}
	if _, pressed := message.(tea.KeyPressMsg); question != "" && !pressed && openQuestion(u.m) != question {
		u.fail("R4: %T closed the question %q", message, question)
	}
	if before.operation != "" && u.m.operation != "" && u.m.operation != before.operation && u.m.restart == nil {
		u.fail("R1: %q took the place of %q", u.m.operation, before.operation)
	}
	// A message that seems to change nothing keeps the drawn screen. Only the age
	// in the header goes on.
	if u.m.unchanged && u.m.screen.current && len(u.steps)%3 == 0 {
		fresh := u.m
		fresh.unchanged, fresh.screen = false, &drawnScreen{}
		if now, shown := ageless(fresh.View().Content), ageless(u.m.View().Content); now != shown {
			u.fail("R7: the screen is outdated after %T: %s", message, firstChange(shown, now))
		}
	}
	// Drawing takes most of the time, so the search looks less often.
	if searching := u.chosen != nil; !u.m.unchanged && !u.idle && (!searching || len(u.steps)%3 == 0) {
		u.look()
	}
}

func firstChange(before, after string) string {
	old := strings.Split(before, "\n")
	for index, line := range strings.Split(after, "\n") {
		if index >= len(old) || old[index] != line {
			return fmt.Sprintf("line %d is %q, not %q", index, strings.TrimSpace(old[min(index, len(old)-1)]), strings.TrimSpace(line))
		}
	}
	return "lines are missing"
}

// uptime counts on by itself, and the rates make room for the age.
var uptime = regexp.MustCompile(`Up(?:time)?: (\d+[dhm] ?)+\s*|[↓↑v^󰇚󰕒] [\d.]+ \w+/s\s*`)

func ageless(screen string) string {
	screen = uptime.ReplaceAllString(ansi.Strip(screen), "")
	header, after, _ := strings.Cut(screen, "\n")
	before, _, _ := strings.Cut(header, "as of ") // it stands on the right
	second, rest, _ := strings.Cut(after, "\n")   // of the large header
	return strings.Join(strings.Fields(before), " ") + "\n" + strings.Join(strings.Fields(second), " ") + "\n" + rest
}

// openQuestion is the question that waits for an answer. The state behind the
// model is shared, so it has to be read before the next message.
func openQuestion(m Model) string {
	switch {
	case m.confirm() != nil && !m.confirm().busy:
		return m.confirm().title
	case m.editor() != nil && m.editor().discardConfirm:
		return "Discard unsaved changes?"
	case m.versions() != nil && m.versions().confirm:
		return "Restore?"
	}
	return ""
}

// look checks the screen.
func (u *randomUse) look() {
	content := u.m.View().Content
	lines, plain := strings.Split(content, "\n"), ansi.Strip(content)
	if len(lines) != u.m.height {
		u.fail("%d rows in a window of %d", len(lines), u.m.height)
	}
	for _, line := range lines {
		if width := ansi.StringWidth(line); width != u.m.width {
			u.fail("a row of %d columns in a window of %d: %q", width, u.m.width, ansi.Strip(line))
		}
	}
	for _, wrong := range []string{"<nil>", "%!", "map[", "unknown action", "0001-01-01"} {
		if strings.Contains(plain, wrong) {
			u.fail("the screen shows %q", wrong)
		}
	}
	if err := taskError(u.m); err != nil && openQuestion(u.m) == "" && !u.m.tooSmall() && !shows(plain, err.Error()) {
		u.fail("R7: the view hides that reading failed: %v", err)
	}
	if news := cmp.Or(errorText(u.m.err), u.m.feedback.text); news != "" && !u.m.tooSmall() && !shows(plain, news) {
		u.fail("R2: %q is not on the screen", news)
	}
	if header, _, _ := strings.Cut(plain, "\n"); !u.good && !u.m.tooSmall() {
		for _, well := range []string{"UP TO DATE", "SYNCING", "SCANNING", "OUT OF SYNC", " DEVICES"} {
			if strings.Contains(header, well) {
				u.fail("R7: %s, but the last answer was an error", well)
			}
		}
	}
	if versions := u.m.versions(); versions != nil && versions.selected > max(0, len(u.m.filteredVersionFiles())-1) {
		u.fail("R8: the cursor stands behind the last version")
	}
	if editor := u.m.editor(); editor != nil && editor.form != nil && editor.form.editing {
		field := editor.form.activeFields()[editor.form.selected]
		if field.spec.kind != fieldSelect && !editor.form.inputFocused() {
			u.fail("R8: the form edits %q, which takes no text, and no key ends it", field.spec.label)
		}
	}
}

// taskError is what went wrong in the open view, unless it reads again.
func taskError(m Model) error {
	var err error
	loading := false
	switch task := m.task.(type) {
	case *editorState:
		err, loading = task.err, task.loading
	case *versionsState:
		err, loading = task.err, task.loading
	case *itemsState:
		err, loading = task.err, task.loading
	case *viewerState:
		err, loading = task.err, task.loading
	case *ignoredState:
		err, loading = task.err, task.loading
	}
	if loading {
		return nil
	}
	return err
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// shows reports whether the screen has the beginning of a text; the rest may
// not fit.
func shows(screen, text string) bool {
	words := []rune(strings.Join(strings.Fields(text), " "))
	return strings.Contains(strings.Join(strings.Fields(screen), " "), string(words[:min(len(words), 20)]))
}

func (u *randomUse) request(command tea.Cmd) {
	if command != nil {
		u.due = append(u.due, command)
	}
}

// answer lets one of the due commands run now: Syncthing gets the request, and
// the TUI its answer. The call with the number failing fails, 0 for none.
func (u *randomUse) answer(which, failing int) {
	if len(u.due) == 0 {
		return
	}
	which %= len(u.due)
	command := u.due[which]
	u.due = slices.Delete(slices.Clone(u.due), which, which+1)
	writes, cutOff := len(u.client.writes), len(u.client.cutOff)
	var baseline json.RawMessage
	if u.m.editor() != nil {
		baseline = u.m.editor().baseline
	}
	u.client.failIn = failing
	message := command()
	failed := failing > 0 && u.client.failIn == 0
	u.client.failIn = 0
	if value := reflect.ValueOf(message); value.IsValid() && value.Kind() == reflect.Slice && value.Type().Elem() == reflect.TypeFor[tea.Cmd]() {
		for index := range value.Len() {
			u.request(value.Index(index).Interface().(tea.Cmd))
		}
		return
	}
	switch message.(type) {
	case nil, tea.RawMsg, tea.QuitMsg, spinner.TickMsg:
		return
	}
	_, form := message.(editorSavedMsg)
	u.checkWrites(u.client.writes[writes:], baseline, form)
	for _, write := range u.client.cutOff[cutOff:] {
		// A scan belongs to the search for conflicts and ends with it,
		// prioritizing only changes an order, new access data ends everything.
		if !strings.HasPrefix(write, "scan") && !strings.HasPrefix(write, "prioritize") && !u.m.link.ended() {
			u.fail("R6: %q was cut off", write)
		}
	}
	before := u.m
	switch message := message.(type) {
	case editorLoadedMsg:
		if editor := u.m.editor(); editor != nil && message.requestID == editor.requestID {
			u.formSaw = len(u.client.writes) + u.renamed
		}
	case hydrationMsg:
		u.good = message.err == nil
	case eventsMsg:
		u.good = message.err == nil
		u.client.events = nil
	}
	u.update(message)
	var generation int64
	switch message := message.(type) {
	case operationMsg:
		generation = message.generation
	case bulkMsg:
		generation = message.generation
	case conflictRestoredMsg:
		generation = message.generation
	case versionsRestoredMsg:
		generation = message.generation
	case editorSavedMsg:
		generation = message.generation
		if message.err != nil && writes+u.renamed == u.formSaw && strings.Contains(message.err.Error(), errConfigChanged.Error()) {
			u.fail("R3: %v, but nobody else changed anything", message.err)
		}
	default:
		return
	}
	if generation != before.generation || u.m.tooSmall() {
		return
	}
	if !u.told(before) {
		u.fail("R2: nothing new on the screen says what became of the change")
	}
	if failed && u.m.err == nil && taskError(u.m) == nil && u.m.feedback.role == roleSuccess {
		u.fail("R2: a refused request is told as %q", u.m.feedback.text)
	}
}

// told reports whether the screen says what became of a change.
func (u *randomUse) told(before Model) bool {
	screen := ansi.Strip(u.m.View().Content)
	if versions := u.m.versions(); versions != nil && len(versions.failures) > 0 {
		return shows(screen, "permission denied")
	}
	for _, err := range []error{u.m.err, taskError(u.m)} {
		if err != nil {
			return shows(screen, err.Error())
		}
	}
	return u.m.restart != nil || u.m.feedback != before.feedback && u.m.feedback.text != "" && shows(screen, u.m.feedback.text)
}

// checkWrites gets what a form was read as, if the writes come from one.
func (u *randomUse) checkWrites(writes []string, baseline json.RawMessage, form bool) {
	for _, write := range writes {
		for _, needsYes := range []string{"delete", "override", "revert", "restart", "shutdown", "restore"} {
			if !strings.HasPrefix(write, needsYes) {
				continue
			}
			yes := slices.Index(u.allowed, write)
			if yes < 0 {
				u.fail("R5: %q without a yes to it; said yes to %q", write, u.allowed)
			}
			u.allowed = slices.Delete(u.allowed, yes, yes+1) // one yes, one change
		}
		for start, newest := range u.newest {
			// These are written field by field, so only that field counts.
			field := map[string]string{"patch options": "minHomeDiskFree", "patch folder/docs": `"label"`}[start]
			undoes := strings.HasPrefix(write, start) && strings.Contains(write, field)
			if undoes && !strings.Contains(write, `"`+newest+`"`) && !strings.Contains(string(baseline), `"`+newest+`"`) && form {
				u.fail("R10: %s overwrites the newer %s", write, newest)
			}
		}
	}
}

// leave lets every answer come and presses esc: the main view must be there.
func (u *randomUse) leave() {
	u.update(tea.WindowSizeMsg{Width: 120, Height: 36})
	u.close(true)
	for range len(u.due) {
		u.answer(0, 0)
	}
	u.close(false)
	if u.m.link.ended() {
		if u.m.operation != "" && len(u.due) == 0 {
			u.fail("R9: %q does not end", u.m.operation)
		}
		return
	}
	// Some minutes without a key: nothing hangs, and the TUI is still connected.
	u.idle = true
	// The answers come one after the other here, so waiting for a restart that
	// never comes takes longer than its two minutes.
	start := time.Now()
	for time.Since(start) < 3*time.Minute || u.m.operation != "" && time.Since(start) < 10*time.Minute {
		if len(u.due) == 0 {
			u.fail("R8: nothing brings the next try")
		}
		u.answer(0, 0)
	}
	if u.m.operation != "" {
		u.fail("R9: %q does not end", u.m.operation)
	}
	if u.m.link != linkOnline {
		u.fail("R8: not connected again")
	}
	u.look()
}

// close leaves every view with esc, also one that still reads. Only a change on
// its way may hold it.
func (u *randomUse) close(running bool) {
	for range 4 {
		u.press("esc")
		if editor := u.m.editor(); editor != nil && editor.discardConfirm {
			u.press("y")
		}
	}
	held := u.m.editor() != nil && u.m.editor().saving || u.m.versions() != nil && u.m.versions().restoring ||
		u.m.confirm() != nil && u.m.confirm().busy
	if u.m.task != nil && !(running && held) {
		u.fail("R8: esc does not leave %T", u.m.task)
	}
}

func (u *randomUse) fail(format string, values ...any) {
	u.problem = fmt.Sprintf(format, values...)
	panic(brokenRule{})
}

func (u *randomUse) text() string {
	lines := "# " + strings.ReplaceAll(u.problem, "\n", " ") + "\n"
	for _, one := range u.steps {
		lines += one.String() + "\n"
	}
	return lines
}

func (u *randomUse) report() string { return u.text() + "\nscreen:\n" + u.screen }
