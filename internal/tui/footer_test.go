// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestFooterHighlightsBracketedKeys(t *testing.T) {
	t.Parallel()
	model := coloredModel()
	plain := ansi.Strip(model.footerView(120))
	for _, wanted := range []string{
		"[tab/S-tab] tabs", "[hjkl] moves",
		"[/] filter", "[enter] details", "[a] actions", "[?] help", "[q] quit",
	} {
		if !strings.Contains(plain, wanted) {
			t.Errorf("footer does not contain %q: %s", wanted, plain)
		}
	}
	styled := model.footerView(120)
	if !strings.Contains(styled, model.styles.accent.Render("[hjkl]")) ||
		!strings.Contains(styled, model.styles.text.Render("moves")) {
		t.Fatalf("footer styles = %q", styled)
	}
	if !strings.Contains(ansi.Strip(styled), "tabs   [hjkl]") {
		t.Fatalf("footer hint spacing = %q", ansi.Strip(styled))
	}
}

// One line at every size, in every view: the most important keys stay.
func TestFooterIsOneLine(t *testing.T) {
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
		"form": {"[enter]edit", "[ctrl-s]save", "[esc]close", "[e]password"},
		"menu": {"[esc]back", "[enter]choose"},
	}
	for tab, name := range map[int]string{
		overviewTab: "overview", conflictsTab: "conflicts", notificationsTab: "notifications",
	} {
		view := model
		view.activeTab = tab
		footers[name] = view.footerView
		keep[name] = []string{"[a]actions", "[?]help", "[q]quit"}
	}
	// What opens something is worth more room than what people find out.
	files, _ := filesModel()
	files.ctrlEnter = true
	keep["overview"] = append(keep["overview"], "[ctrl+enter]open in files")
	footers["overview"] = files.footerView
	files.focus = filesFocus
	keep["tree"] = append(keep["overview"][:3:3], "[ctrl+enter]open directory")
	footers["tree"] = files.footerView
	for name, footer := range footers {
		for width := minimumWidth; width <= 200; width++ {
			line := ansi.Strip(footer(width))
			if strings.Contains(line, "\n") || ansi.StringWidth(line) != width {
				t.Fatalf("%s at %d columns: %q", name, width, line)
			}
			for _, wanted := range keep[name] {
				if !strings.Contains(strings.ReplaceAll(line, "] ", "]"), wanted) {
					t.Fatalf("%s at %d columns lost %q: %q", name, width, wanted, line)
				}
			}
		}
	}
	if wide := ansi.Strip(files.footerView(125)); !strings.Contains(wide, "details") || !strings.Contains(wide, "tabs") {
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
