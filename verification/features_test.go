// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package verification

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// feature is one entry of features.toml, which explains the fields.
type feature struct {
	Name, Class, Rules string
	Ways, Writes       map[string]string
}

// stage is what a stage of tests/e2e does and checks.
type stage struct {
	Name    string
	Direct  bool
	Steps   []string
	Wire    []string
	Changes []string
	Exists  []string `toml:"disk_exists"`
	Absent  []string `toml:"disk_absent"`
}

// TestFeatureMap compares features.toml with the code and follows its proofs.
// With -v it lists the gaps.
func TestFeatureMap(t *testing.T) {
	var file struct {
		Reads   []string
		Feature []feature
	}
	decoded, err := toml.DecodeFile("features.toml", &file)
	if err != nil {
		t.Fatal(err)
	}
	if unknown := decoded.Undecoded(); len(unknown) > 0 {
		t.Fatalf("unknown keys %v", unknown)
	}
	code := readOffered(t)
	proofs := proofs{code: code, stages: readStages(t), covered: runTests(t, file.Feature)}

	ways, calls := maps.Clone(code.ways), maps.Clone(code.calls)
	for _, name := range file.Reads {
		if !calls[name] {
			t.Errorf("reads: %s is gone", name)
		}
		delete(calls, name)
	}
	var gaps []string
	for _, feature := range file.Feature {
		check := func(what, proof string, problems func() []string) {
			if proof == "" && feature.Class != "C" {
				t.Errorf("%s: %s: no proof and no reason", feature.Name, what)
			}
			if why, gap := strings.CutPrefix(proof, "gap: "); gap || proof == "" {
				gaps = append(gaps, fmt.Sprintf("%s  %s: %s  %s", feature.Class, feature.Name, what, why))
				return
			}
			for _, problem := range problems() {
				t.Errorf("%s: %s: %s", feature.Name, what, problem)
			}
		}
		for _, way := range slices.Sorted(maps.Keys(feature.Ways)) {
			for _, one := range split(way) {
				if _, shows := strings.CutPrefix(one, "shows "); !shows && code.ways[one] == nil {
					t.Errorf("%s: %s is gone", feature.Name, one)
				}
				delete(ways, one)
			}
			check(way, feature.Ways[way], func() []string { return proofs.ofWay(feature.Class, way, feature.Ways[way]) })
		}
		for _, call := range slices.Sorted(maps.Keys(feature.Writes)) {
			if !code.calls[call] {
				t.Errorf("%s: the request %s is gone", feature.Name, call)
			}
			delete(calls, call)
			check("request "+call, feature.Writes[call], func() []string { return proofs.ofRequest(feature.Writes[call]) })
		}
	}
	for _, way := range slices.Sorted(maps.Keys(ways)) {
		t.Errorf("features.toml lacks %q", way)
	}
	for _, call := range slices.Sorted(maps.Keys(calls)) {
		t.Errorf("features.toml lacks the request %s", call)
	}
	slices.Sort(gaps)
	for _, gap := range gaps {
		t.Log("gap:", gap)
	}
}

// split turns "key updateMenu up k" into "key updateMenu up" and "... k".
func split(way string) []string {
	fields := strings.Fields(way)
	if len(fields) < 3 {
		return []string{way}
	}
	var ways []string
	for _, key := range fields[2:] {
		ways = append(ways, fields[0]+" "+fields[1]+" "+key)
	}
	return ways
}

type proofs struct {
	code    offered
	stages  map[string]*stage
	covered map[string]string // the coverage of each Go test
}

// ofWay lists what the proofs leave open. Keys that run the same code need only
// one proof together.
func (p proofs) ofWay(class, way, proof string) []string {
	all := make(map[string][]string) // by place
	for _, one := range split(way) {
		where := fmt.Sprint(p.places(one))
		all[where] = append(all[where], one)
	}
	open := maps.Clone(all)
	var problems []string
	for _, name := range strings.Fields(proof) {
		stage, covered := p.stages[name], p.covered[name]
		switch {
		case stage == nil && covered == "":
			problems = append(problems, name+" does not exist")
			continue
		case stage == nil && class == "A":
			problems = append(problems, name+" is a Go test, which does not prove a change")
		case class == "A":
			problems = append(problems, stage.lacks(name)...)
		}
		used := false
		for where, ways := range all {
			if slices.ContainsFunc(ways, func(one string) bool {
				return stage != nil && stage.goes(one, p.code) ||
					slices.ContainsFunc(p.places(one), func(place place) bool { return place.in(covered) })
			}) {
				used = true
				delete(open, where)
			}
		}
		if !used {
			problems = append(problems, name+" never goes there")
		}
	}
	for _, ways := range open {
		if class == "C" {
			break
		}
		problems = append(problems, "nothing proves "+strings.Join(ways, ", "))
	}
	return problems
}

func (p proofs) ofRequest(name string) []string {
	if p.stages[name] == nil {
		return []string{"there is no stage " + name}
	}
	return p.stages[name].lacks(name)
}

func (p proofs) places(way string) []place {
	if function, ok := strings.CutPrefix(way, "shows "); ok {
		return []place{p.code.bodies[function]}
	}
	return p.code.ways[way]
}

func readStages(t *testing.T) map[string]*stage {
	t.Helper()
	paths, err := filepath.Glob("../tests/e2e/phases/*.toml")
	if err != nil || len(paths) == 0 {
		t.Fatal("no phases", err)
	}
	stages := make(map[string]*stage)
	for _, path := range paths {
		var phase struct {
			ID     int
			Direct bool
			Stage  []*stage
		}
		if _, err := toml.DecodeFile(path, &phase); err != nil {
			t.Fatal(err)
		}
		for _, one := range phase.Stage {
			one.Direct = phase.Direct
			stages[strconv.Itoa(phase.ID)+"/"+one.Name] = one
		}
	}
	return stages
}

// lacks says what is missing for the stage to prove a change: a message on the
// screen is not enough.
func (s *stage) lacks(name string) []string {
	var problems []string
	if len(s.Wire) == 0 && !s.Direct {
		problems = append(problems, name+" checks no request")
	}
	asks := slices.ContainsFunc(s.Steps, func(step string) bool { return strings.HasPrefix(step, "world expect") })
	if len(s.Changes)+len(s.Exists)+len(s.Absent) == 0 && !asks {
		problems = append(problems, name+" does not check what became of the request")
	}
	return problems
}

func (s *stage) goes(way string, code offered) bool {
	switch kind, rest, _ := strings.Cut(way, " "); kind {
	case "menu":
		return slices.ContainsFunc(s.Steps, func(step string) bool { return code.chooses(step, rest) })
	case "key":
		return slices.Contains(s.Steps, "key "+strings.Fields(rest)[1])
	}
	return false
}

// chooses reports whether the step picks an entry of that action: among all
// labels it starts with, the longest is meant.
func (o offered) chooses(step, action string) bool {
	entry, ok := strings.CutPrefix(step, "select ")
	if !ok {
		return false
	}
	longest := ""
	for _, labels := range o.labels {
		for _, label := range labels {
			if strings.HasPrefix(entry, label) && len(label) > len(longest) {
				longest = label
			}
		}
	}
	return longest != "" && slices.Contains(o.labels[action], longest)
}

// runTests runs every Go test that the map names on its own and returns what
// code it covered.
func runTests(t *testing.T, features []feature) map[string]string {
	t.Helper()
	covered := make(map[string]string)
	for _, feature := range features {
		for _, proof := range feature.Ways {
			for name := range strings.FieldsSeq(proof) {
				if strings.HasPrefix(name, "Test") {
					covered[name] = ""
				}
			}
		}
	}
	directory := t.TempDir()
	binary := filepath.Join(directory, "tui.test.exe") // Windows wants the ending
	build := exec.Command("go", "test", "-c", "-cover", "-o", binary, "./internal/tui")
	build.Dir = ".."
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	for name := range covered {
		profile := filepath.Join(directory, name)
		test := exec.Command(binary, "-test.v", "-test.run=^"+name+"$", "-test.coverprofile="+profile)
		test.Dir = "../internal/tui"
		output, err := test.CombinedOutput()
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !strings.Contains(string(output), "--- PASS: "+name) {
			continue // no such test
		}
		text, err := os.ReadFile(profile)
		if err != nil {
			t.Fatal(err)
		}
		covered[name] = string(text)
	}
	return covered
}

// in reports whether the coverage profile says that the place ran. Its lines
// are "path/file.go:12.30,14.2 1 1": from, to, statements, how often.
func (p place) in(profile string) bool {
	for line := range strings.Lines(profile) {
		path, rest, _ := strings.Cut(line, ":")
		if filepath.Base(path) != p.file {
			continue
		}
		var first, last, column, statements, times int
		if _, err := fmt.Sscanf(rest, "%d.%d,%d.%d %d %d", &first, &column, &last, &column, &statements, &times); err != nil {
			continue
		}
		if first <= p.first && last >= p.first && times > 0 {
			return true
		}
	}
	return false
}
