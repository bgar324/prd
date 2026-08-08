package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/bgar324/prd/internal/ghclient"
	"github.com/bgar324/prd/internal/model"
)

// Update routes messages and key events.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.ensureVisible()
		return m, nil
	case tickMsg:
		cmds := []tea.Cmd{waitForTick(m.cfg.Refresh)}
		if !m.refreshing && m.mode != modeError && m.ready {
			m.refreshing = true
			cmds = append(cmds, m.fetchCmd())
		}
		return m, tea.Batch(cmds...)

	case bootErrMsg:
		m.bootErr = msg.err
		m.mode = modeError
		return m, nil

	case bootResultMsg:
		m.repo = msg.repo
		m.user = msg.user
		m.ready = true
		m.refreshing = false
		m.applyFetch(msg.prs, msg.err)
		return m, nil

	case fetchResultMsg:
		m.refreshing = false
		m.applyFetch(msg.prs, msg.err)
		return m, nil

	case checksResultMsg:
		if m.mode == modeChecks && m.checks.number == msg.number {
			m.checks.loading = false
			m.checks.err = ""
			if msg.err != nil {
				m.checks.err = msg.err.Error()
			} else {
				m.checks.checks = sortChecks(msg.checks)
				m.checks.sel = firstFailedOrZero(msg.checks)
			}
		}
		return m, nil

	case actionResultMsg:
		m.confirm.err = ""
		m.mode = modeDashboard
		if msg.err != nil {
			m.toast = toastState{text: "error: " + msg.err.Error(), at: time.Now()}
		} else {
			m.toast = toastState{text: msg.toast, at: time.Now()}
		}
		// Mutations change GitHub state; refresh to reflect them.
		if msg.err == nil && msg.refresh {
			m.refreshing = true
			return m, m.fetchCmd()
		}
		return m, nil
	}

	// Key handling is mode-specific.
	if k, ok := msg.(tea.KeyMsg); ok {
		return m.handleKey(k)
	}
	return m, nil
}

// applyFetch swaps in fresh PR data atomically (old state stays until success),
// prunes stale categories, and re-derives the visible list.
func (m *Model) applyFetch(prs []model.PullRequest, err error) {
	if err != nil {
		m.refreshErr = shortErr(err)
		return // keep existing prs; don't destroy data on transient failure
	}
	m.prs = prs
	m.refreshErr = ""
	m.lastRefresh = time.Now()
	nums := make([]int, 0, len(prs))
	for _, p := range prs {
		nums = append(nums, p.Number)
	}
	m.store.Cleanup(m.repo.Key, nums)
	m.rebuild()
}

func shortErr(err error) string {
	s := err.Error()
	if len(s) > 96 {
		s = s[:96] + "…"
	}
	return s
}
func (m Model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.mode == modeError {
		if isQuit(k) {
			return m, tea.Quit
		}
		return m, nil
	}

	// ctrl+c quits everywhere; plain 'q' only quits from the dashboard (in
	// modals it closes the modal instead).
	if k.String() == "ctrl+c" {
		return m, tea.Quit
	}
	if m.mode == modeDashboard && k.String() == "q" {
		return m, tea.Quit
	}

	switch m.mode {
	case modeFilter:
		return m.filterKey(k)
	case modeDetail:
		return m.dismissModal(k)
	case modeHelp:
		return m.dismissModal(k)
	case modeChecks:
		return m.checksKey(k)
	case modeConfirm:
		return m.confirmKey(k)
	case modePicker:
		return m.pickerKey(k)
	default:
		return m.dashboardKey(k)
	}
}

func (m Model) dismissModal(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if k.String() == "esc" || k.String() == "q" || k.String() == "enter" {
		m.mode = modeDashboard
	}
	return m, nil
}

func (m Model) dashboardKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "j", "down":
		m.moveSelection(1)
	case "k", "up":
		m.moveSelection(-1)
	case "G":
		m.moveSelection(len(m.items))
	case "g":
		m.moveSelection(-len(m.items))
	case "1":
		m.setCategorized("active")
	case "2":
		m.setCategorized("waiting")
	case "3":
		m.setCategorized("parked")
	case "h", "left":
		m.moveSelectionCategory(-1)
	case "l", "right":
		m.moveSelectionCategory(1)
	case "C":
		return m.openPicker()
	case "r":
		if !m.refreshing {
			m.refreshing = true
			return m, m.fetchCmd()
		}
	case "/":
		m.mode = modeFilter
		m.filterInput.Focus()
		m.filterInput.Reset()
		return m, textinputCmd(m.filterInput)
	case "esc":
		if m.filter.Active() {
			m.filter = model.Filter{}
			m.filterInput.Reset()
			m.rebuild()
		}
	case "?":
		m.mode = modeHelp
	case "enter", "o":
		return m.openSelected()
	case "c":
		return m.openChecks()
	case "v":
		if _, ok := m.selected(); ok {
			m.mode = modeDetail
		}
	case "y":
		return m.copySelectedURL()
	case "m":
		return m.startConfirm(confirmMerge)
	case "d":
		return m.startDraftConfirm()
	case "u":
		return m.startConfirm(confirmUpdate)
	}
	return m, nil
}

func (m Model) filterKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.mode = modeDashboard
		m.filter = model.Filter{}
		m.filterInput.Reset()
		m.rebuild()
		return m, nil
	case "enter":
		m.mode = modeDashboard
		m.filter.Query = m.filterInput.Value()
		m.rebuild()
		return m, nil
	case "ctrl+c":
		m.mode = modeDashboard
		m.filter = model.Filter{}
		m.filterInput.Reset()
		m.rebuild()
		return m, nil
	}
	// quick-view prefixes (typed as the whole field)
	var cmd tea.Cmd
	m.filterInput, cmd = m.filterInput.Update(k)
	m.filter.Query = m.filterInput.Value()
	applyQuickFromQuery(&m)
	m.rebuild()
	return m, cmd
}

// applyQuickFromQuery recognises a few whole-field quick views.
func applyQuickFromQuery(m *Model) {
	q := strings.TrimSpace(m.filterInput.Value())
	m.filter.Quick = model.QuickNone
	switch q {
	case "all":
		m.filter.Quick = model.QuickAll
	case "failing":
		m.filter.Quick = model.QuickFailing
	case "running":
		m.filter.Quick = model.QuickRunning
	case "review":
		m.filter.Quick = model.QuickReview
	case "green":
		m.filter.Quick = model.QuickGreen
	case "drafts":
		m.filter.Quick = model.QuickDrafts
	}
}

func (m Model) checksKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc", "q", "c":
		m.mode = modeDashboard
	case "j", "down":
		if m.checks.sel < len(m.checks.checks)-1 {
			m.checks.sel++
		}
	case "k", "up":
		if m.checks.sel > 0 {
			m.checks.sel--
		}
	case "enter", "o":
		if len(m.checks.checks) > 0 {
			ch := m.checks.checks[m.checks.sel]
			if ch.Link != "" {
				return m, openURLCmd(ch.Link)
			}
		}
	}
	return m, nil
}

func (m Model) confirmKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	ks := k.String()
	if m.confirm.kind == confirmMerge {
		switch ks {
		case "esc", "n":
			m.mode = modeDashboard
		case "tab", "right":
			m.confirm.mergeMethod = (m.confirm.mergeMethod + 1) % 3
		case "shift+tab", "left":
			m.confirm.mergeMethod = (m.confirm.mergeMethod + 2) % 3
		case " ":
			m.confirm.delBranch = !m.confirm.delBranch
		case "enter", "y":
			return m.runConfirmedMerge()
		}
		return m, nil
	}
	switch ks {
	case "esc", "n":
		m.mode = modeDashboard
	case "enter", "y":
		return m.runConfirmedAction()
	}
	return m, nil
}

// --- action starters ---

func (m Model) openSelected() (tea.Model, tea.Cmd) {
	p, ok := m.selected()
	if !ok {
		return m, nil
	}
	num := p.Number
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := m.client.OpenInBrowser(ctx, m.repo, num)
		return actionResultMsg{toast: fmt.Sprintf("opened #%d in browser", num), err: err, refresh: false}
	}
}

func (m Model) copySelectedURL() (tea.Model, tea.Cmd) {
	p, ok := m.selected()
	if !ok {
		return m, nil
	}
	url := p.URL
	return m, func() tea.Msg {
		if err := ghclient.CopyToClipboard(url); err != nil {
			return actionResultMsg{err: err}
		}
		return actionResultMsg{toast: "copied PR URL"}
	}
}

func (m Model) openChecks() (tea.Model, tea.Cmd) {
	p, ok := m.selected()
	if !ok {
		return m, nil
	}
	m.mode = modeChecks
	m.checks = checksState{number: p.Number, loading: true}
	return m, m.loadChecksCmd(p.Number)
}

func (m Model) startConfirm(kind confirmKind) (tea.Model, tea.Cmd) {
	p, ok := m.selected()
	if !ok {
		return m, nil
	}
	m.confirm = confirmState{kind: kind, number: p.Number, title: p.Title}
	m.mode = modeConfirm
	return m, nil
}

func (m Model) startDraftConfirm() (tea.Model, tea.Cmd) {
	p, ok := m.selected()
	if !ok {
		return m, nil
	}
	if p.IsDraft {
		m.confirm = confirmState{kind: confirmReady, number: p.Number, title: p.Title}
	} else {
		m.confirm = confirmState{kind: confirmDraft, number: p.Number, title: p.Title}
	}
	m.mode = modeConfirm
	return m, nil
}

func (m Model) runConfirmedMerge() (tea.Model, tea.Cmd) {
	cf := m.confirm
	method := ghclient.MergeSquash
	switch cf.mergeMethod {
	case 1:
		method = ghclient.MergeMerge
	case 2:
		method = ghclient.MergeRebase
	}
	repo := m.repo
	m.mode = modeDashboard
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := m.client.Merge(ctx, repo, cf.number, method, cf.delBranch)
		toast := fmt.Sprintf("merged #%d", cf.number)
		if cf.delBranch {
			toast += " (+branch deleted)"
		}
		return actionResultMsg{toast: toast, err: err, refresh: true}
	}
}

func (m Model) runConfirmedAction() (tea.Model, tea.Cmd) {
	cf := m.confirm
	repo := m.repo
	m.mode = modeDashboard
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		switch cf.kind {
		case confirmDraft:
			err := m.client.SetDraft(ctx, repo, cf.number, true)
			return actionResultMsg{toast: fmt.Sprintf("#%d → draft", cf.number), err: err, refresh: true}
		case confirmReady:
			err := m.client.SetDraft(ctx, repo, cf.number, false)
			return actionResultMsg{toast: fmt.Sprintf("#%d → ready for review", cf.number), err: err, refresh: true}
		case confirmUpdate:
			err := m.client.UpdateBranch(ctx, repo, cf.number, false)
			return actionResultMsg{toast: fmt.Sprintf("updating #%d branch", cf.number), err: err, refresh: true}
		}
		return actionResultMsg{}
	}
}

func openURLCmd(url string) tea.Cmd {
	return func() tea.Msg {
		_ = ghclient.New().OpenURL(context.Background(), url)
		return actionResultMsg{toast: "opened link"}
	}
}

// --- helpers ---

func isQuit(k tea.KeyMsg) bool {
	return k.String() == "q" || k.String() == "ctrl+c"
}

func textinputCmd(_ interface{}) tea.Cmd { return nil }

func sortChecks(chs []model.Check) []model.Check {
	out := append([]model.Check(nil), chs...)
	// failures first, then running, then pass, then skipped — within group keep name order.
	rank := func(c model.Check) int {
		switch {
		case c.Failed():
			return 0
		case c.Running():
			return 1
		case c.Passed():
			return 2
		default:
			return 3
		}
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && (rank(out[j]) < rank(out[j-1])); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func firstFailedOrZero(chs []model.Check) int {
	for i, c := range chs {
		if c.Failed() {
			return i
		}
	}
	return 0
}

// --- category picker ---

// pickerRows returns the rows shown in the picker: every available category
// (built-ins + customs) plus a trailing "+ new category" entry.
func (m Model) pickerRows() []pickerRow {
	cats := m.categories()
	rows := make([]pickerRow, 0, len(cats)+1)
	cur := ""
	if p, ok := m.selected(); ok {
		cur = m.categoryOf(p)
	} else if m.picker.number != 0 {
		cur = m.store.CategoryFor(m.repo.Key, m.picker.number)
	}
	for _, c := range cats {
		if c.Key == "done" {
			continue
		}
		rows = append(rows, pickerRow{cat: c, current: c.Key == cur})
	}
	rows = append(rows, pickerRow{newCat: true})
	return rows
}

type pickerRow struct {
	cat     model.Category
	current bool
	newCat  bool
}

func (m Model) openPicker() (tea.Model, tea.Cmd) {
	p, ok := m.selected()
	if !ok {
		m.toast = toastState{text: "no PR selected — j/k onto a PR first", at: time.Now()}
		return m, nil
	}
	ti := textinput.New()
	ti.Prompt = ""
	ti.CharLimit = 40
	ti.Placeholder = "category name"
	m.picker = pickerState{number: p.Number, input: ti}
	m.mode = modePicker
	return m, nil
}

func (m Model) pickerKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Naming sub-mode captures all input.
	if m.picker.naming {
		return m.pickerNamingKey(k)
	}
	rows := m.pickerRows()
	switch k.String() {
	case "esc", "q":
		m.mode = modeDashboard
	case "j", "down":
		if m.picker.sel < len(rows)-1 {
			m.picker.sel++
		}
	case "k", "up":
		if m.picker.sel > 0 {
			m.picker.sel--
		}
	case "enter":
		if m.picker.sel >= 0 && m.picker.sel < len(rows) {
			row := rows[m.picker.sel]
			if row.newCat {
				m.picker.naming = true
				m.picker.err = ""
				m.picker.input.Reset()
				m.picker.input.Focus()
				return m, m.picker.input.Cursor.BlinkCmd()
			}
			_ = m.store.SetCategory(m.repo.Key, m.picker.number, row.cat.Key)
			m.mode = modeDashboard
			m.rebuild()
		}
	case "n":
		m.picker.naming = true
		m.picker.input.Reset()
		m.picker.input.Focus()
		return m, m.picker.input.Cursor.BlinkCmd()
	case "x":
		// delete the focused custom category (members fall back to active)
		if m.picker.sel >= 0 && m.picker.sel < len(rows) {
			row := rows[m.picker.sel]
			if !row.newCat && !row.cat.IsBuiltin() {
				_ = m.store.DeleteCustomCategory(m.repo.Key, row.cat.Key)
				m.picker.err = ""
				if m.picker.sel > 0 {
					m.picker.sel--
				}
				m.rebuild()
			}
		}
	}
	return m, nil
}

func (m Model) pickerNamingKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.picker.naming = false
		m.picker.input.Blur()
		return m, nil
	case "enter":
		name := m.picker.input.Value()
		c, err := m.store.AddCustomCategory(m.repo.Key, name)
		if err != nil {
			m.picker.err = err.Error()
			return m, nil
		}
		_ = m.store.SetCategory(m.repo.Key, m.picker.number, c.Key)
		m.picker.naming = false
		m.mode = modeDashboard
		m.rebuild()
		return m, nil
	}
	var cmd tea.Cmd
	m.picker.input, cmd = m.picker.input.Update(k)
	return m, cmd
}
