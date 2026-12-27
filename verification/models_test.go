// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build models

package verification

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TLC checks a model in every state it can reach. It needs Java 11 or later.
const (
	tlcURL = "https://github.com/tlaplus/tlaplus/releases/download/v1.7.4/tla2tools.jar"
	tlcSum = "936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88"
)

// TestModels checks the rules of every model, and that each planted mistake
// breaks the rule it is about: a rule that cannot fail says nothing.
func TestModels(t *testing.T) {
	jar := tlc(t)
	for _, model := range models {
		t.Run(model.name+"/"+model.config, func(t *testing.T) {
			t.Parallel()
			if broken := check(t, jar, model, "none"); broken != "" {
				t.Errorf("breaks %s; read the path with the statechart skill", broken)
			}
		})
		for mistake, rule := range model.mistakes {
			t.Run(model.name+"/"+mistake, func(t *testing.T) {
				t.Parallel()
				if broken := check(t, jar, model, mistake); broken != rule {
					t.Errorf("breaks %q, want %s", broken, rule)
				}
			})
		}
	}
}

// check runs one model with a planted mistake and returns the first rule that
// breaks, or "" when all hold in every state.
func check(t *testing.T, jar string, model model, mistake string) string {
	t.Helper()
	directory := t.TempDir()
	config := string(read(t, filepath.Join(model.name, model.config+".cfg")))
	planted := strings.Replace(config, `Mistake = "none"`, `Mistake = "`+mistake+`"`, 1)
	if mistake != "none" && planted == config {
		t.Fatalf("%s.cfg has no Mistake to plant", model.config)
	}
	module := model.module + ".tla"
	for name, text := range map[string][]byte{module: read(t, filepath.Join(model.name, module)), model.module + ".cfg": []byte(planted)} {
		if err := os.WriteFile(filepath.Join(directory, name), text, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// TLC unpacks its library under a fixed name, so every run needs its own
	// temporary directory.
	command := exec.CommandContext(t.Context(), "java", "-Djava.io.tmpdir="+directory, "-XX:+UseParallelGC", "-Xmx600m",
		"-cp", jar, "tlc2.TLC", model.module)
	command.Dir = directory
	output, _ := command.CombinedOutput() // a broken rule is an error, too
	if found := regexp.MustCompile(`Invariant (\w+) is violated`).FindSubmatch(output); found != nil {
		return string(found[1])
	}
	if !strings.Contains(string(output), "No error has been found") {
		t.Fatalf("TLC did not finish:\n%s", output)
	}
	return ""
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// tlc returns the pinned checker, fetched once into the user's cache.
func tlc(t *testing.T) string {
	t.Helper()
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	jar := filepath.Join(cache, "syncshell-tui-models", "tla2tools-1.7.4.jar")
	pinned := func(text []byte) bool {
		sum := sha256.Sum256(text)
		return hex.EncodeToString(sum[:]) == tlcSum
	}
	if text, err := os.ReadFile(jar); err == nil && pinned(text) {
		return jar
	}
	response, err := http.Get(tlcURL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	text, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !pinned(text) {
		t.Fatalf("%s is not the pinned TLC", tlcURL)
	}
	// Renamed when complete, as another run may read it.
	part := filepath.Join(filepath.Dir(jar), "part-"+strconv.Itoa(os.Getpid()))
	if err := errors.Join(os.MkdirAll(filepath.Dir(jar), 0o700), os.WriteFile(part, text, 0o600), os.Rename(part, jar)); err != nil {
		t.Fatal(err)
	}
	return jar
}
