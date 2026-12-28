//go:build e2e

// Command e2e drives the built TUI by keyboard against two disposable
// Syncthing instances and judges the result from outside the UI.
//
//	go run -tags e2e ./tests/e2e [-phase tests/e2e/phases/1-overview.toml]
//
// Exit codes: 0 pass, 1 fail, 2 invalid evidence. Evidence goes to
// ~/.cache/syncshell-tui-e2e/runs/<timestamp>/.
package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"golang.org/x/image/font"
)

type stage struct {
	Name    string
	Steps   []string
	Wire    *[]string
	Changes *[]string
	UI      []struct{ Text string }
	// Paths that must or must not exist afterwards.
	DiskExists []string `toml:"disk_exists"`
	DiskAbsent []string `toml:"disk_absent"`
}

type phase struct {
	ID     int
	Title  string
	Folder string
	Size   [2]int
	Direct bool // no proxy, so no wire checks
	Cold   bool // no Syncthing yet: the TUI starts the first one
	// Settings is a tui.toml. Such a phase says itself where the TUI starts.
	Settings string
	Stage    []stage
}

// hostTheme lets the theme in while the world stays isolated; liveMode adds
// shots of a real terminal window on the host's desktop.
var hostTheme, liveMode bool

// tuiDir and tuiArgs pick the TUI under test, by default this repo's; another
// TUI (such as a reference implementation) runs in the same world.
var tuiDir, tuiArgs, tuiBuilt string

func main() {
	// Inside the live window, the same binary relays for the TUI.
	if len(os.Args) > 4 && os.Args[1] == "relay" {
		if err := relay(os.Args[2], os.Args[3], os.Args[4], os.Args[5:]); err != nil {
			fmt.Fprintln(os.Stderr, "relay:", err)
			time.Sleep(10 * time.Second) // keep the window open to read it
		}
		return
	}
	pattern := flag.String("phase", "tests/e2e/phases/*.toml", "phase file or glob; each phase gets a fresh world")
	flag.BoolVar(&hostTheme, "host-theme", false, "let the TUI read the host's Omarchy theme")
	flag.BoolVar(&liveMode, "live", false, "run the TUI in a real terminal window on the host's Hyprland and shoot it too (implies -host-theme)")
	flag.StringVar(&tuiDir, "tui", "./cmd/syncshell-tui", "main package of the TUI under test, built in its own module")
	flag.StringVar(&tuiBuilt, "built", "", "the TUI under test, already built")
	flag.StringVar(&tuiArgs, "tui-args", "--config {config} --color always --icons unicode", "TUI arguments; {config} is A's config.xml")
	flag.Parse()
	hostTheme = hostTheme || liveMode
	phases, _ := filepath.Glob(*pattern)
	worst := 2 // no phase found is invalid evidence
	for i, path := range phases {
		code, err := run(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, "e2e:", path+":", err)
		}
		if i == 0 || code > worst {
			worst = code
		}
	}
	os.Exit(worst)
}

func run(phasePath string) (int, error) {
	var ph phase
	cache, err := os.UserCacheDir()
	if err == nil {
		var meta toml.MetaData
		if meta, err = toml.DecodeFile(phasePath, &ph); err == nil && len(meta.Undecoded()) > 0 {
			err = fmt.Errorf("unknown keys %v", meta.Undecoded())
		}
	}
	if err != nil {
		return 2, err
	}
	base := filepath.Join(cache, "syncshell-tui-e2e")
	runDir := filepath.Join(base, "runs", fmt.Sprintf("%s-p%d", time.Now().Format("20060102-150405"), ph.ID))
	report := []string{fmt.Sprintf("# Phase %d: %s\n", ph.ID, ph.Title)}
	defer func() {
		_ = os.WriteFile(filepath.Join(runDir, "report.md"), []byte(strings.Join(report, "\n")+"\n"), 0o644)
		fmt.Println(runDir)
	}()
	binary := filepath.Join(base, "syncshell-tui")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if tuiBuilt != "" {
		binary = tuiBuilt
	}
	w := newWorld(filepath.Join(base, "world"))
	w.direct = ph.Direct
	defer w.stop()
	var t *term
	var desk *live
	err = os.MkdirAll(runDir, 0o755)
	if err == nil {
		err = buildAndStart(w, binary, ph)
	}
	args := strings.Fields(strings.ReplaceAll(tuiArgs, "{config}", filepath.Join(w.a.home, "config.xml")))
	if err == nil && ph.Settings != "" {
		file := filepath.Join(w.root, "home", ".config", "syncshell", "tui.toml")
		err = errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(ph.Settings), 0o644))
	}
	if ph.Cold {
		args = []string{"--color", "always"} // finds the configuration by itself
	}
	switch {
	case err != nil:
	case liveMode:
		desk, t, err = startLive(tuiEnv(w), binary, args...)
	default:
		t, err = startTerm(ph.Size[0], ph.Size[1], hostPalette(), tuiEnv(w), binary, args...)
	}
	if desk != nil {
		defer desk.close()
	}
	if errors.Is(err, errNeedsSandbox) {
		report = append(report, "- skipped: "+err.Error())
		return 0, err
	}
	if err != nil {
		report = append(report, "world: invalid: "+err.Error())
		return 2, err
	}
	defer t.close()
	face, code := loadFace(), 0
	if !ph.Cold && ph.Settings == "" { // it starts in the files, the phases start in the folders
		if err := errors.Join(t.waitText(`\[Files\]`, expectTimeout), t.key("tab"), t.waitText(`\[Folders\]`, expectTimeout)); err != nil {
			return 2, err
		}
	}
	for _, st := range ph.Stage {
		mark := len(w.writes())
		before, err := w.config()
		if err == nil {
			err = runSteps(t, desk, w, ph.Folder, st.Steps, runDir, face)
		}
		after, cerr := w.config()
		wire := w.writes()[mark:]
		_ = os.WriteFile(filepath.Join(runDir, st.Name+".wire"), []byte(strings.Join(wire, "\n")+"\n"), 0o644)
		changes := configChanges(before, after)
		_ = os.WriteFile(filepath.Join(runDir, st.Name+".changes"), []byte(strings.Join(changes, "\n")+"\n"), 0o644)
		if err = errors.Join(err, cerr); err != nil {
			_ = t.shot(filepath.Join(runDir, st.Name+"-invalid"), face)
			report = append(report, fmt.Sprintf("- %s: invalid\n  - %v", st.Name, err))
			return 2, err
		}
		problems := check(st, wire, changes, t.text(), w.ids())
		report = append(report, fmt.Sprintf("- %s: %s", st.Name, map[bool]string{true: "pass", false: "fail"}[len(problems) == 0]))
		for _, problem := range problems {
			report, code = append(report, "  - "+problem), 1
		}
	}
	return code, nil
}

func buildAndStart(w *world, binary string, ph phase) error {
	if tuiBuilt == "" {
		build := exec.Command("go", "build", "-o", binary, ".")
		build.Dir = tuiDir
		if out, err := build.CombinedOutput(); err != nil {
			return fmt.Errorf("build: %v: %s", err, out)
		}
	}
	if ph.Cold {
		return w.startCold()
	}
	return w.start(ph.Folder)
}

func runSteps(t *term, desk *live, w *world, folder string, steps []string, runDir string, face font.Face) error {
	for _, step := range steps {
		verb, arg, _ := strings.Cut(w.ids().Replace(step), " ")
		var err error
		switch verb {
		case "key", "type":
			switch {
			case verb == "key" && (arg == "a" || arg == "ctrl+p"):
				err = t.openMenu(arg)
			case verb == "key" && arg == "esc":
				err = t.leave()
			default:
				err = t.key(arg)
			}
		case "wait_text":
			pattern, timeout := arg, 10*time.Second
			if i := strings.LastIndex(arg, " "); i > 0 {
				if seconds, perr := strconv.Atoi(arg[i+1:]); perr == nil {
					pattern, timeout = arg[:i], time.Duration(seconds)*time.Second
				}
			}
			err = t.waitText(pattern, timeout)
		case "pause":
			seconds, perr := strconv.Atoi(arg)
			time.Sleep(time.Duration(seconds) * time.Second)
			err = perr
		case "select":
			err = t.selectEntry(arg)
		case "random":
			seconds, perr := strconv.Atoi(arg)
			if err = perr; err == nil {
				err = useAtRandom(t, w, time.Duration(seconds)*time.Second, runDir)
			}
		case "world":
			err = w.do(folder, arg)
		case "shot":
			err = t.shot(filepath.Join(runDir, arg), face)
			if err == nil && desk != nil {
				err = desk.shot(filepath.Join(runDir, arg+"-live.png"))
			}
		default:
			err = fmt.Errorf("unknown step")
		}
		if err != nil {
			return fmt.Errorf("%s: %w", step, err)
		}
	}
	return nil
}

// check compares only the keys a stage names.
func check(st stage, wire, changes []string, screen string, ids *strings.Replacer) []string {
	var problems []string
	for _, list := range []*[]string{st.Wire, st.Changes} {
		for i := range len(nilSafe(list)) {
			(*list)[i] = ids.Replace((*list)[i])
		}
	}
	if st.Wire != nil && !slices.Equal(wire, *st.Wire) {
		problems = append(problems, fmt.Sprintf("wire = %q, want %q", wire, *st.Wire))
	}
	if st.Changes != nil && !slices.Equal(changes, *st.Changes) {
		problems = append(problems, fmt.Sprintf("changes = %q, want %q", changes, *st.Changes))
	}
	for _, path := range st.DiskExists {
		if _, err := os.Stat(ids.Replace(path)); err != nil {
			problems = append(problems, fmt.Sprintf("disk: %s missing", path))
		}
	}
	for _, path := range st.DiskAbsent {
		if _, err := os.Stat(ids.Replace(path)); err == nil {
			problems = append(problems, fmt.Sprintf("disk: %s still exists", path))
		}
	}
	for _, ui := range st.UI {
		if !regexp.MustCompile(ui.Text).MatchString(screen) {
			problems = append(problems, fmt.Sprintf("ui %q not on screen", ui.Text))
		}
	}
	return problems
}

// configChanges names added (+), removed (-) and changed (~) folders and
// devices, as "+folder ID", and changed top-level sections, with the fields
// that changed: "~folder ID paused=true".
func configChanges(before, after map[string]any) []string {
	var out []string
	for _, kind := range []struct{ section, key, name string }{
		{"folders", "id", "folder"}, {"devices", "deviceID", "device"}} {
		old, cur := byKey(before[kind.section], kind.key), byKey(after[kind.section], kind.key)
		for id, value := range cur {
			if prev, ok := old[id]; !ok {
				out = append(out, "+"+kind.name+" "+id)
			} else if !reflect.DeepEqual(prev, value) {
				out = append(out, "~"+kind.name+" "+id+changedFields(prev, value))
			}
		}
		for id := range old {
			if _, ok := cur[id]; !ok {
				out = append(out, "-"+kind.name+" "+id)
			}
		}
	}
	for section := range after {
		if section != "folders" && section != "devices" && !reflect.DeepEqual(before[section], after[section]) {
			out = append(out, "~"+section+changedFields(before[section], after[section]))
		}
	}
	slices.Sort(out)
	return out
}

// changedFields names the fields that differ, with the new value of simple ones.
func changedFields(before, after any) string {
	old, _ := before.(map[string]any)
	cur, _ := after.(map[string]any)
	var out strings.Builder
	for _, name := range slices.Sorted(maps.Keys(cur)) {
		if reflect.DeepEqual(old[name], cur[name]) {
			continue
		}
		out.WriteString(" " + name)
		switch value := cur[name].(type) {
		case string, bool, float64:
			if name != "urUniqueId" { // random
				fmt.Fprintf(&out, "=%v", value)
			}
		}
	}
	return out.String()
}

func byKey(list any, key string) map[string]any {
	out := map[string]any{}
	items, _ := list.([]any)
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out[fmt.Sprint(m[key])] = m
		}
	}
	return out
}

func nilSafe(list *[]string) []string {
	if list == nil {
		return nil
	}
	return *list
}

// tuiEnv is the world's environment, plus the host's theme locations with
// -host-theme.
func tuiEnv(w *world) []string {
	home, err := os.UserHomeDir()
	if !hostTheme || err != nil {
		return w.env()
	}
	env := append(w.env(), "XDG_STATE_HOME="+cmp.Or(os.Getenv("XDG_STATE_HOME"), filepath.Join(home, ".local", "state")),
		"XDG_CONFIG_HOME="+cmp.Or(os.Getenv("XDG_CONFIG_HOME"), filepath.Join(home, ".config")))
	if root := os.Getenv("OMARCHY_PATH"); root != "" {
		env = append(env, "OMARCHY_PATH="+root)
	}
	return env
}

// hostPalette is the active Omarchy theme's terminal palette, with
// -host-theme.
func hostPalette() string {
	home, err := os.UserHomeDir()
	if !hostTheme || err != nil {
		return ""
	}
	state := cmp.Or(os.Getenv("XDG_STATE_HOME"), filepath.Join(home, ".local", "state"))
	return filepath.Join(state, "omarchy", "current", "theme", "alacritty.toml")
}
