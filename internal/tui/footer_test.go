// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestFooterHighlightsBracketedKeys(t *testing.T) {
	t.Parallel()
	model := coloredModel()
	model.width, model.height = 120, 40
	styled := model.footerView(120)
	var rows []string
	for row := range strings.SplitSeq(ansi.Strip(styled), "\n") {
		rows = append(rows, strings.TrimSpace(row))
	}
	if want := []string{
		"[1-3] tabs  [tab] views  [hjkl] moves   [enter] details",
		"[a]ctions   [/] filter   [ctrl+p] menu  [?] help         [q]uit",
	}; !slices.Equal(rows, want) {
		t.Errorf("footer = %q, want %q", rows, want)
	}
	if !strings.Contains(styled, model.styles.accent.Render("[hjkl]")) ||
		!strings.Contains(styled, model.styles.accent.Render("[q]")+model.styles.text.Render("uit")) {
		t.Fatalf("footer styles = %q", styled)
	}
}

// As many rows at every size, in every view: the most important keys stay.
func TestFooterKeepsItsHeight(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.link = linkOnline
	model.updatedAt = time.Now()
	form := &formState{}
	footers := map[string]func(width int) string{
		"form": func(width int) string {
			return renderFooterHints(model.styles, width, append(form.footerHints(),
				footerHint{"e", "password", 0}, footerHint{"q", "quit", 4})...)
		},
		"menu": model.taskFooterView,
	}
	keep := map[string][]string{
		"form": {"[enter]edit", "[ctrl-s]save", "[e]password"},
		"menu": {"[esc]back", "[enter]choose"},
	}
	for name, surface := range map[string]task{
		"about": &viewerState{kind: viewerAbout}, "logs": &viewerState{kind: viewerLogs},
		"items":   &itemsState{kind: syncthing.ItemsNeeded, folderIDs: []string{"a", "b"}},
		"ignored": &ignoredState{}, "versions": &versionsState{},
	} {
		view := model
		view.task = surface
		footers[name] = view.taskFooterView
		keep[name] = []string{"[esc]close"}
	}
	keep["about"] = append(keep["about"], "[h/l]tabs")
	for tab, name := range map[int]string{
		overviewTab: "overview", conflictsTab: "conflicts", notificationsTab: "notifications",
	} {
		view := model
		view.activeTab = tab
		footers[name] = view.footerView
		keep[name] = []string{"[a]ctions", "[ctrl+p]menu", "[?]help", "[q]uit"}
	}
	// What opens something is worth more room than what people find out.
	files, _ := filesModel()
	keep["overview"] = append(keep["overview"], "[o]pen")
	footers["overview"] = files.footerView
	files.focus = filesFocus
	keep["tree"] = append(keep["overview"][:3:3], "[o]pen")
	footers["tree"] = files.footerView
	for name, footer := range footers {
		for width := minimumWidth; width <= 200; width++ {
			line := ansi.Strip(footer(width))
			rows := strings.Split(line, "\n")
			if len(rows) != footerRows(keep[name][0] == "[a]ctions") {
				t.Fatalf("%s at %d columns: %q", name, width, line)
			}
			for _, row := range rows {
				if ansi.StringWidth(row) != width {
					t.Fatalf("%s at %d columns: %q", name, width, row)
				}
			}
			for _, wanted := range keep[name] {
				if !strings.Contains(strings.ReplaceAll(line, "] ", "]"), wanted) {
					t.Fatalf("%s at %d columns lost %q: %q", name, width, wanted, line)
				}
			}
		}
	}
	if wide := ansi.Strip(files.footerView(125)); !strings.Contains(wide, "details") || !strings.Contains(wide, "views") {
		t.Errorf("there is room for all: %q", wide)
	}
	model.width, model.height = 80, 24
	assertFrameGeometry(t, model.View().Content, model.width, model.height)
}

func TestFeedbackFooterUsesItsRole(t *testing.T) {
	t.Parallel()
	model := coloredModel()
	for _, role := range []statusRole{roleSuccess, roleWarning, roleDanger} {
		model.feedback = footerNote{text: "message", role: role}
		if footer := model.footerView(80); !strings.Contains(footer, model.roleStyle(role).Render("message")) {
			t.Errorf("role %d footer = %q", role, footer)
		}
	}
	if model.roleStyle(roleDanger).Render("x") == model.roleStyle(roleSuccess).Render("x") {
		t.Fatal("danger and success feedback look the same")
	}
}

// The notifications tab offered "[/] filter", which does not exist there.
func TestNotificationsOfferNoFilter(t *testing.T) {
	t.Parallel()
	m := slotModel()
	for tab, want := range map[int]bool{notificationsTab: false, conflictsTab: true, overviewTab: true} {
		m.activeTab = tab
		if got := strings.Contains(m.footerView(120), "filter"); got != want {
			t.Errorf("tab %d: filter offered %v, want %v", tab, got, want)
		}
	}
}

// "Discard unsaved changes?" showed the form's keys, which do nothing there.
func TestDiscardQuestionShowsItsOwnKeys(t *testing.T) {
	t.Parallel()
	m := savingEditorModel(true)
	m.editor().saving = false
	footer := m.footerView(120)
	if !strings.Contains(footer, "discard") || !strings.Contains(footer, "keep editing") ||
		strings.Contains(footer, "ctrl-s") || strings.Contains(footer, "tabs") {
		t.Fatalf("footer during the discard question: %q", footer)
	}
}

// A change that still runs has the footer, but must not hide what the user
// just did or what became of something else.
func TestRunningChangeDoesNotHideNews(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m, pause := m.updateKey(keyPress('p'))
	if !strings.Contains(screen(m), "folder pause") {
		t.Fatalf("the running change is not shown:\n%s", screen(m))
	}
	for _, key := range []rune{'s', 'a'} {
		refused := sendAll(m, keyPress(key))
		if !strings.Contains(screen(refused), refused.feedback.text) || refused.feedback.text == "" {
			t.Errorf("%c is refused without a visible reason, only %q", key, refused.feedback.text)
		}
	}

	// A form saved while the pause runs fails before the pause succeeds.
	m.task = &editorState{requestID: 1, saving: true}
	m = sendAll(m, editorSavedMsg{generation: m.generation, requestID: 1, err: &savedPartly{done: "saved: gui; not saved", err: errors.New("options")}})
	for _, result := range []tea.Msg{nil, pause()} {
		if result != nil {
			m = sendAll(m, result)
		}
		if !strings.Contains(screen(m), "not saved: options") {
			t.Errorf("after %T the failed save is not shown:\n%s", result, screen(m))
		}
	}
	if !strings.Contains(screen(m), "docs paused") {
		t.Errorf("the pause ended without a word:\n%s", screen(m))
	}
	m.err, m.linkErr = nil, errors.New("connection refused")
	if !strings.Contains(screen(m), "docs paused") {
		t.Errorf("the lost connection hides what became of the pause:\n%s", screen(m))
	}
}

// What starts in the same column of both rows: that is what makes the footer
// easy to read.
func TestFooterRowsStandBelowEachOther(t *testing.T) {
	t.Parallel()
	m, _ := filesModel()
	m.width, m.height = 120, 30
	place := func(row, hint string) int {
		if at := strings.Index(row, hint); at >= 0 {
			return at
		}
		t.Fatalf("no %q in %q", hint, row)
		return 0
	}
	for m.focus = filesFocus; m.focus <= devicesFocus; m.focus++ {
		m.keepSelections()
		rows := strings.Split(ansi.Strip(m.footerView(120)), "\n")
		pairs := [][2]string{{"[1-3]", "[a]"}, {"[tab]", "[/]"}, {"[hjkl]", "[ctrl+p]"}, {"[enter]", "[?]"}}
		if m.focus != devicesFocus {
			pairs = append(pairs, [2]string{"[o]", "[q]"})
		}
		for _, pair := range pairs {
			top, bottom := place(rows[0], pair[0]), place(rows[1], pair[1])
			if pair[1] == "resize" {
				continue // it follows its key, whatever is above
			}
			if top != bottom {
				t.Errorf("view %d: %s starts at %d, %s at %d", m.focus, pair[0], top, pair[1], bottom)
			}
		}
	}
}
