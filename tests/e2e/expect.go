//go:build e2e

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const expectTimeout = 60 * time.Second

// expect waits until something is true outside the TUI. A message on its
// screen proves nothing.
//
//	expect a|b PATH FIELD JSON     the answer to GET PATH has JSON at FIELD,
//	                               such as queued.0.name or devices.{b}.name;
//	                               "." is all of it
//	expect_file a|b NAME TEXT      the file in that instance's folder has TEXT
//	expect_no_file a|b NAME        it is gone
//	expect_restart                 A was started again since the last time
//	expect_end                     A has ended by itself, without an error
func (w *world) expect(folder, verb, arg string) error {
	switch verb {
	case "expect_restart":
		return waitFor(func() error {
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.a.starts <= w.a.seen {
				return errors.New("instance a was not started again")
			}
			w.a.seen = w.a.starts
			return nil
		})
	case "expect_end":
		select {
		case <-w.a.done:
		case <-time.After(expectTimeout):
			return errors.New("instance a still runs")
		}
		if code := w.a.cmd.ProcessState.ExitCode(); code != 0 {
			return fmt.Errorf("instance a ended with code %d", code)
		}
		return nil
	}
	name, rest, _ := strings.Cut(arg, " ")
	st := map[string]*instance{"a": w.a, "b": w.b}[name]
	if st == nil {
		return fmt.Errorf("no instance %q", name)
	}
	target, rest, _ := strings.Cut(rest, " ")
	file := filepath.Join(w.root, "fx", name, folder, target)
	switch verb {
	case "expect":
		field, want, _ := strings.Cut(rest, " ")
		return waitFor(func() error {
			var answer any
			if err := w.api(st, "GET", target, nil, &answer); err != nil {
				return err
			}
			got, _ := json.Marshal(at(answer, field))
			if string(got) != want {
				return fmt.Errorf("%s of %s is %s", field, target, got)
			}
			return nil
		})
	case "expect_file":
		return waitFor(func() error {
			text, err := os.ReadFile(file)
			if err == nil && strings.TrimSpace(string(text)) != rest {
				err = fmt.Errorf("%s has %q", file, text)
			}
			return err
		})
	case "expect_no_file":
		return waitFor(func() error {
			if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("%s is still there (%v)", file, err)
			}
			return nil
		})
	}
	return fmt.Errorf("unknown check %q", verb)
}

func waitFor(check func() error) error {
	deadline := time.Now().Add(expectTimeout)
	for {
		err := check()
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func at(value any, path string) any {
	if path == "." {
		return value
	}
	for key := range strings.SplitSeq(path, ".") {
		switch parent := value.(type) {
		case map[string]any:
			value = parent[key]
		case []any:
			index, err := strconv.Atoi(key)
			if err != nil { // a device ID
				value = byKey(parent, "deviceID")[key]
				continue
			}
			if index >= len(parent) {
				return nil
			}
			value = parent[index]
		default:
			return nil
		}
	}
	return value
}
