package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/bgar324/prd/internal/ghclient"
	"github.com/bgar324/prd/internal/model"
	"github.com/bgar324/prd/internal/store"
)

func testModel() Model {
	// path "" makes Save a no-op; state lives in memory only.
	st, _ := store.Load("")
	m := Model{
		cfg:         Config{Refresh: time.Minute},
		store:       st,
		repo:        ghclient.Repo{Key: "github.com/o/r", NameWithOwner: "o/r"},
		ready:       true,
		mode:        modeDashboard,
		filterInput: newFilterInput(),
		width:       120,
		height:      40,
	}
	m.prs = []model.PullRequest{
		{Number: 100, Title: "First", State: "OPEN", Mergeable: "MERGEABLE"},
		{Number: 200, Title: "Second", State: "OPEN", Mergeable: "MERGEABLE"},
	}
	m.rebuild()
	return m
}

func keyRunes(s string) tea.KeyMsg {
	r := []rune(s)
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: r}
}

var keyEnter = tea.KeyMsg{Type: tea.KeyEnter}
var keyEsc = tea.KeyMsg{Type: tea.KeyEscape}

// drive applies a sequence of key events to a model value and returns the
// evolved model, proving the picker flow without a real terminal.
func drive(m Model, keys ...tea.KeyMsg) Model {
	cur := m
	for _, k := range keys {
		res, _ := cur.Update(k)
		cur = res.(Model)
	}
	return cur
}

func TestPickerCreatesCustomCategoryAndAssigns(t *testing.T) {
	m := testModel()
	m = drive(m,
		keyRunes("C"),         // open picker
		keyRunes("n"),         // start naming
		keyRunes("Project A"), // type name
		keyEnter,              // create + assign
	)
	if m.mode != modeDashboard {
		t.Fatalf("expected dashboard, mode=%v", m.mode)
	}
	cats := m.store.Categories(m.repo.Key)
	if len(cats) != 4 || cats[3].Key != "project-a" {
		t.Fatalf("custom category not created: %+v", cats)
	}
	if got := m.store.CategoryFor(m.repo.Key, 100); got != "project-a" {
		t.Fatalf("PR 100 should be in project-a, got %q", got)
	}
	// It now renders as its own section.
	title := m.catTitle("project-a")
	if title != "Project A" {
		t.Fatalf("title lookup wrong: %q", title)
	}
	m.rebuild()
	if len(m.items) != 2 || m.items[0].cat != "active" || m.items[1].cat != "project-a" || m.items[1].pr.Number != 100 {
		t.Fatalf("expected [{200 active},{100 project-a}], got %+v", m.items)
	}
}

func TestPickerAssignsExistingGroup(t *testing.T) {
	m := testModel()
	// Move from active to the third group and assign.
	m = drive(m, keyRunes("C"), keyRunes("j"), keyRunes("j"), keyEnter)
	if got := m.store.CategoryFor(m.repo.Key, 100); got != "parked" {
		t.Fatalf("expected parked, got %q", got)
	}
	if m.mode != modeDashboard {
		t.Fatalf("picker should close after assign, mode=%v", m.mode)
	}
}

func TestPickerEscCancels(t *testing.T) {
	m := testModel()
	m = drive(m, keyRunes("C"), keyEsc)
	if m.mode != modeDashboard {
		t.Fatalf("esc should close picker, mode=%v", m.mode)
	}
	// Nothing assigned.
	if got := m.store.CategoryFor(m.repo.Key, 100); got != "active" {
		t.Fatalf("expected unchanged active, got %q", got)
	}
}

func TestPickerRenamesMovesAndDeletesDefaultGroup(t *testing.T) {
	m := testModel()
	m = drive(m, keyRunes("C"), keyRunes("r"))
	m.picker.input.SetValue("DOING")
	m = drive(m, keyEnter)
	if title := m.catTitle("active"); title != "DOING" {
		t.Fatalf("renamed title = %q", title)
	}

	m = drive(m, keyRunes("J"))
	cats := m.store.Categories(m.repo.Key)
	if cats[0].Key != "waiting" || cats[1].Key != "active" {
		t.Fatalf("default group did not move: %+v", cats)
	}

	m = drive(m, keyRunes("x"))
	if len(m.store.Categories(m.repo.Key)) != 3 || m.picker.deleteKey != "active" {
		t.Fatal("first x should only request deletion confirmation")
	}
	m = drive(m, keyRunes("y"))
	cats = m.store.Categories(m.repo.Key)
	if len(cats) != 2 || cats[0].Key != "waiting" {
		t.Fatalf("default group was not deleted: %+v", cats)
	}
	if got := m.store.CategoryFor(m.repo.Key, 100); got != "waiting" {
		t.Fatalf("deleted group's PRs should move to waiting, got %q", got)
	}
}

func TestPickerCollapsesAndReopensEmptyDashboard(t *testing.T) {
	m := testModel()
	m = drive(m, keyRunes("C"), keyRunes(" "))
	if !m.collapsed["active"] || len(m.items) != 0 {
		t.Fatalf("active should be collapsed with no visible PR rows: %+v", m.items)
	}
	if view := m.renderDashboard(); !strings.Contains(view, "▸ ACTIVE (2)") {
		t.Fatalf("collapsed group header missing from dashboard:\n%s", view)
	}
	m = drive(m, keyEsc, keyRunes("C"))
	if m.mode != modePicker || m.picker.number != 0 {
		t.Fatal("group manager should open without a visible PR")
	}
	m = drive(m, keyRunes(" "))
	if m.collapsed["active"] || len(m.items) != 2 {
		t.Fatalf("active should expand back to two rows: %+v", m.items)
	}
}

func TestMoveSelectionCategoryCyclesThroughCustoms(t *testing.T) {
	m := testModel()
	// Create a custom group, then h/l should be able to reach it.
	m = drive(m, keyRunes("C"), keyRunes("n"), keyRunes("Project A"), keyEnter)
	// PR 100 is now project-a. Move selection back to it and press h repeatedly
	// then l — it should traverse active..parked..project-a without error.
	m.moveSelectionCategory(-1) // project-a -> parked
	if got := m.store.CategoryFor(m.repo.Key, 100); got != "parked" {
		t.Fatalf("h from custom should go to parked, got %q", got)
	}
	m.moveSelectionCategory(1) // parked -> project-a
	if got := m.store.CategoryFor(m.repo.Key, 100); got != "project-a" {
		t.Fatalf("l should reach custom, got %q", got)
	}
}
