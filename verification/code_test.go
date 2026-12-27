// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

// Package verification holds the rules that the TUI promises to keep and the
// state machine models that check them. See README.md.
package verification

import (
	"bytes"
	"crypto/sha256"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "the models were compared with the code as it is now")

type model struct {
	name, module, config string
	code                 []string          // functions of internal/tui that it describes
	mistakes             map[string]string // planted mistake -> the rule that it breaks
}

var models = []model{
	{"writes", "Writes", "Writes", []string{
		"slotTaken", "startWrite", "startBulk", "updateOperation", "updateBulk", "pauseSelected",
		"openContextMenu", "openNoticeMenu", "updateNoticeKey", "updateMenu", "updateMainKey", "updateKey",
		"askConfirmation", "updateConfirm", "restoreConflictAction", "updateConflictRestored",
		"startLocalAction", "updateLocalAction", "unignoreSelected",
		"saveEditor", "persistEditor", "writeEditorDocument", "writeConfigChanges", "writeFolderShares",
		"updateEditorSaved", "updateEditor", "saveSteps.do", "saveSteps.err",
		"updateVersionsKey", "restoreSelectedVersions", "updateVersionsRestored",
	}, map[string]string{
		"SecondWrite":        "R1_OneChangeAtATime",
		"UnignoreInView":     "R2_EveryAnswerIsSeen",
		"WaitSurvivesLink":   "R2_SpinnerIsTrue",
		"PartKeepsForm":      "R3_PartlySavedIsSaid",
		"PartSaidButKept":    "R3_NobodyIsBlamed",
		"AnyAnswerCloses":    "R4_QuestionStays",
		"NoQuestion":         "R5_NothingWithoutAYes",
		"DiscardWhileSaving": "R6_NotCutOff",
		"LeaveVersions":      "R6_NotCutOff",
		"QuitWhileRestoring": "R6_NotCutOff",
		"WaitForever":        "R9_WaitEnds",
		"WaitWithoutLink":    "R9_WaitEnds",
	}},
	{"link", "Link", "Link", []string{
		"startHydration", "firstHydrationCmd", "updateHydration", "expireRestart", "refreshSoon",
		"scheduleReconcile", "pollEventsCmd", "updateEvents",
	}, map[string]string{
		"PollFailsQuietly":  "R7_OnlineIsTrue",
		"LaterReplacesSoon": "R7_ChangesShowSoon",
		"NoFirstRetry":      "R8_KeepsTrying",
		"PollStops":         "R8_ListensAgain",
		"RetryClearsError":  "R8_NoFlicker",
	}},
	{"firststart", "FirstStart", "FirstStart", []string{
		"updateFirstStartKey", "updateFirstStart", "NewFirstStart",
	}, map[string]string{
		"ProbesAfterFailure": "R4_WaitsOnlyForTheUser",
		"StartsItself":       "R5_OnlyAfterTheKey",
		"FailureIgnored":     "R9_StartEnds",
	}},
	{"firststart", "FirstStart", "Missing", nil, map[string]string{
		"StartsMissing": "R5_MissingNeverStarts",
	}},
}

const compared = "compared.txt"

// TestModelsDescribeTheCode fails when a function changed that a model
// describes: until somebody compares the two, the model proves nothing.
func TestModelsDescribeTheCode(t *testing.T) {
	functions := functionSums(t, "../internal/tui")
	var now strings.Builder
	for _, model := range models {
		for _, name := range model.code {
			sum, ok := functions[name]
			if !ok {
				t.Errorf("model %s describes %s, which is gone", model.name, name)
			}
			fmt.Fprintf(&now, "%s %s %s\n", sum, model.name, name)
		}
	}
	if *update {
		if err := os.WriteFile(compared, []byte(now.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadFile(compared)
	if err != nil {
		t.Fatal(err)
	}
	known := make(map[string]bool)
	// Git on Windows may have given the file other line ends.
	for line := range strings.Lines(strings.ReplaceAll(string(before), "\r\n", "\n")) {
		known[line] = true
	}
	for line := range strings.Lines(now.String()) {
		if !known[line] {
			fields := strings.Fields(line)
			t.Errorf("%s changed: compare it with the model %s, then run go test ./verification -update", fields[2], fields[1])
		}
	}
}

// functionSums returns a checksum of every function of a package without its
// comments, by name; methods of other types than Model as "type.name".
func functionSums(t *testing.T, directory string) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(directory, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	sums := make(map[string]string)
	for _, file := range parseFiles(t, token.NewFileSet(), files) {
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok {
				continue
			}
			var text bytes.Buffer
			if err := printer.Fprint(&text, token.NewFileSet(), function); err != nil {
				t.Fatal(err)
			}
			sums[functionName(function)] = fmt.Sprintf("%x", sha256.Sum256(text.Bytes()))[:12]
		}
	}
	return sums
}

// parseFiles parses the files that are not tests, by path.
func parseFiles(t *testing.T, set *token.FileSet, paths []string) map[string]*ast.File {
	t.Helper()
	files := make(map[string]*ast.File)
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(set, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files[path] = file
	}
	return files
}

func functionName(function *ast.FuncDecl) string {
	if function.Recv == nil {
		return function.Name.Name
	}
	receiver := function.Recv.List[0].Type
	if pointer, ok := receiver.(*ast.StarExpr); ok {
		receiver = pointer.X
	}
	if name, ok := receiver.(*ast.Ident); ok && name.Name != "Model" {
		return name.Name + "." + function.Name.Name
	}
	return function.Name.Name
}
