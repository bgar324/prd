package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/bgar324/prd/internal/model"
)

// View renders the current state. It is pure: it never mutates the model.
func (m Model) View() string {
	if m.width == 0 {
		return "starting…"
	}
	switch m.mode {
	case modeError:
		return m.renderError()
	case modeDetail:
		return m.renderDetail()
	case modeChecks:
		return m.renderChecks()
	case modeHelp:
		return m.renderHelp()
	case modeConfirm:
		return m.renderConfirm()
	case modePicker:
		return m.renderPicker()
	default:
		return m.renderDashboard()
	}
}

// ---------- dashboard ----------

func (m Model) renderDashboard() string {
	var b strings.Builder
	b.WriteString(m.renderHeader())
	b.WriteByte('\n')

	lines := m.renderListLines()
	ch := m.contentHeight()
	if m.offset > len(lines) {
		m.offset = 0
	}
	end := m.offset + ch
	if end > len(lines) {
		end = len(lines)
	}
	visible := lines
	if m.offset < len(lines) {
		visible = lines[m.offset:end]
	}
	for _, l := range visible {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	// pad to fill content height so the footer stays anchored
	for i := len(visible); i < ch; i++ {
		b.WriteByte('\n')
	}

	b.WriteString(m.renderFooter())
	return b.String()
}

func (m Model) renderHeader() string {
	left := "PRD — " + repoStyle.Render(m.repoDisplay())
	meta := m.renderMeta()
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(meta)
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + meta + "\n" + rule(m.width)
}

func (m Model) repoDisplay() string {
	if m.repo.NameWithOwner != "" {
		return m.repo.NameWithOwner
	}
	if m.cfg.Repo != "" {
		return m.cfg.Repo
	}
	return "…"
}

func (m Model) renderMeta() string {
	parts := []string{}
	if m.refreshing {
		parts = append(parts, okStyle.Render("refreshing…"))
	} else if m.refreshErr != "" {
		parts = append(parts, errStyle.Render("last refresh failed"))
	} else if !m.lastRefresh.IsZero() {
		parts = append(parts, metaStyle.Render("refreshed "+relTime(m.lastRefresh)))
	}
	if m.filter.Active() {
		tag := "filter: " + m.filter.Query
		if m.filter.Quick != model.QuickNone {
			tag = "filter: " + m.filter.Quick.Label()
		}
		parts = append(parts, keyStyle.Render(tag))
	}
	if m.toast.text != "" && time.Since(m.toast.at) < 4*time.Second {
		parts = append(parts, okStyle.Render(m.toast.text))
	}
	return strings.Join(parts, metaStyle.Render(" · "))
}

// ---------- list ----------

// renderListLines builds the grouped PR list. Empty and collapsed groups keep
// their headers so they remain understandable and manageable.
func (m Model) renderListLines() []string {
	if len(m.prs) == 0 {
		msg := "No open PRs found."
		if m.filter.Active() {
			msg = "No PRs match the filter."
		} else if m.refreshErr != "" {
			msg = "No PRs loaded yet (" + m.refreshErr + ")"
		} else if !m.ready {
			msg = "Loading…"
		}
		return []string{metaStyle.Render("  " + msg)}
	}

	counts := make(map[string]int)
	matched := 0
	for _, p := range m.prs {
		if m.filter.Match(p) {
			counts[m.categoryOf(p)]++
			matched++
		}
	}
	if matched == 0 {
		return []string{metaStyle.Render("  No PRs match the filter.")}
	}

	var lines []string
	itemIndex := 0
	selected := m.curIdx()
	for categoryIndex, cat := range m.categories() {
		if categoryIndex > 0 {
			lines = append(lines, "")
		}
		toggle := "▾"
		if m.collapsed[cat.Key] {
			toggle = "▸"
		}
		header := fmt.Sprintf(" %s %s (%d)", toggle, cat.Title, counts[cat.Key])
		lines = append(lines, sectStyle.Render(header))
		if m.collapsed[cat.Key] {
			continue
		}
		for itemIndex < len(m.items) && m.items[itemIndex].cat == cat.Key {
			it := m.items[itemIndex]
			l1, l2 := m.renderRow(it.pr, itemIndex == selected)
			lines = append(lines, l1, l2)
			itemIndex++
		}
	}
	return lines
}

func (m Model) catTitle(key string) string {
	for _, c := range m.categories() {
		if c.Key == key {
			return c.Title
		}
	}
	return key
}

func (m Model) renderRow(p model.PullRequest, selected bool) (string, string) {
	marker := " "
	if selected {
		marker = selGlyph.Render("❯")
	}
	numStr := numStyle.Render(fmt.Sprintf("#%d", p.Number))
	prefix := " " + marker + " " + numStr + "  "

	titleAvail := m.width - lipgloss.Width(prefix)
	if titleAvail < 8 {
		titleAvail = 8
	}
	title := ansi.Truncate(p.Title, titleAvail, "…")
	ttlStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(cText))
	if p.IsDraft {
		ttlStyle = draftTtl
	}
	if p.Behind {
		title = warnStyle.Render("↓ ") + ttlStyle.Render(title)
	} else {
		title = ttlStyle.Render(title)
	}
	line1 := prefix + title

	// status line, indented under the title
	indent := strings.Repeat(" ", lipgloss.Width(prefix))
	cols := []string{m.ciCol(p), m.reviewCol(p), m.mergeCol(p)}
	if p.Behind {
		cols = append(cols, warnStyle.Render("↓ behind"))
	}
	joined := strings.Join(cols, "   ")

	badge := m.renderBadge(p.Badge())
	room := m.width - lipgloss.Width(indent) - lipgloss.Width(joined) - lipgloss.Width(badge) - 2
	pad := 3
	if room < 3 {
		pad = 1
	}
	line2 := indent + joined + strings.Repeat(" ", pad) + badge
	return line1, line2
}

func (m Model) ciCol(p model.PullRequest) string {
	g, l := p.CIColumn()
	if p.CI.State == model.CINone {
		return metaStyle.Render("— no checks")
	}
	return colorGlyph(g).Render(g) + " " + footStyle.Render(l)
}

func (m Model) reviewCol(p model.PullRequest) string {
	g, l := p.ReviewColumn()
	if l == "" {
		return metaStyle.Render("— no review")
	}
	return colorGlyph(g).Render(g) + " " + footStyle.Render(l)
}

func (m Model) mergeCol(p model.PullRequest) string {
	g, l := p.MergeColumn()
	return colorGlyph(g).Render(g) + " " + footStyle.Render(l)
}

func (m Model) renderBadge(b model.Badge) string {
	col := badgeColor(b)
	st := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(col))
	return st.Render(b.Label())
}

func colorGlyph(g string) lipgloss.Style {
	return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(glyphColor(g)))
}

// ---------- footer ----------

func (m Model) renderFooter() string {
	if m.mode == modeFilter {
		return rule(m.width) + "\n" + keyStyle.Render("/") + " " + m.filterInput.View() +
			"  " + footStyle.Render("esc clear · enter done")
	}
	hints := []hint{
		{"j/k", "move"}, {"1-3", "group"}, {"h/l", "shift group"}, {"C", "groups"},
		{"enter", "open"}, {"c", "checks"}, {"v", "detail"}, {"r", "refresh"},
		{"/", "filter"}, {"?", "help"}, {"q", "quit"},
	}
	s := renderHints(hints, m.width)
	return rule(m.width) + "\n" + s
}

type hint struct{ key, desc string }

// ---------- modals ----------

func (m Model) renderDetail() string {
	p, ok := m.selected()
	if !ok {
		return m.renderDashboard()
	}
	rows := []string{
		titleStyle.Render(fmt.Sprintf("DETAIL — #%d", p.Number)),
		"",
		"  " + p.Title,
		"",
		kv("URL", truncateURL(p.URL, m.width-16)),
		kv("Branch", p.Head+" → "+p.Base),
		kv("Author", p.Author),
		kv("Updated", relTime(p.UpdatedAt)),
		kv("Review", reviewLine(p)),
		kv("Merge", mergeLine(p)),
		kv("Labels", labelLine(p.Labels)),
		kv("Reviewers", p.ReviewersString()),
		kv("Checks", checksSummaryLine(p.CI)),
		kv("State", p.State),
		"",
		footStyle.Render("  esc/q close"),
	}
	return m.placeModal(rows)
}

func renderHints(hints []hint, width int) string {
	sep := footStyle.Render(" · ")
	var b strings.Builder
	for _, h := range hints {
		if b.Len() > 0 {
			b.WriteString(sep)
		}
		b.WriteString(keyStyle.Render(h.key) + " " + footStyle.Render(h.desc))
	}
	return ansi.Truncate(b.String(), width, "…")
}
func (m Model) renderChecks() string {
	title := titleStyle.Render(fmt.Sprintf("CHECKS — #%d", m.checks.number))
	rows := []string{title, ""}
	if m.checks.loading {
		rows = append(rows, metaStyle.Render("  loading…"))
	} else if m.checks.err != "" {
		rows = append(rows, errStyle.Render("  "+m.checks.err))
	} else if len(m.checks.checks) == 0 {
		rows = append(rows, metaStyle.Render("  no checks"))
	} else {
		var pass, run, fail, skip int
		for _, c := range m.checks.checks {
			switch {
			case c.Failed():
				fail++
			case c.Running():
				run++
			case c.Passed():
				pass++
			default:
				skip++
			}
		}
		_ = skip
		sel := m.checks.sel
		for i, c := range m.checks.checks {
			marker := "  "
			if i == sel {
				marker = selGlyph.Render(" ❯")
			}
			rows = append(rows, marker+" "+checkLine(c))
		}
		rows = append(rows, "")
		summary := fmt.Sprintf("%d checks — %d passed, %d running, %d failed", len(m.checks.checks), pass, run, fail)
		rows = append(rows, metaStyle.Render("  "+summary))
		rows = append(rows, footStyle.Render("  j/k move · enter open selected · esc close"))
	}
	return m.placeModal(rows)
}

func checkLine(c model.Check) string {
	var g string
	var col string
	switch {
	case c.Failed():
		g, col = "✕", cRed
	case c.Running():
		g, col = "◷", cYellow
	case c.Passed():
		g, col = "✓", cGreen
	default:
		g, col = "•", cDim
	}
	name := lipgloss.NewStyle().Foreground(lipgloss.Color(cText)).Render(c.Name)
	return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(col)).Render(g) + " " + name
}

func (m Model) renderHelp() string {
	rows := []string{
		titleStyle.Render("PRD — HELP"),
		"",
		helpRow("j / k / ↑ / ↓", "move selection"),
		helpRow("1 / 2 / 3", "assign to the first / second / third group"),
		helpRow("h / l / ← / →", "shift selected PR to the adjacent group"),
		helpRow("C", "assign and manage groups"),
		helpRow("space / r / x", "collapse / rename / delete focused group"),
		helpRow("J / K", "move focused group down / up"),
		helpRow("n", "create a group"),
		helpRow("c", "detailed checks view"),
		helpRow("v", "PR detail panel"),
		helpRow("y", "copy PR URL"),
		helpRow("r", "refresh now"),
		helpRow("/", "filter (number/title/branch/label, or: all/failing/running/review/green/drafts)"),
		helpRow("m", "merge PR (with confirmation)"),
		helpRow("d", "toggle draft / ready (with confirmation)"),
		helpRow("u", "update branch (with confirmation)"),
		helpRow("G / g", "jump to bottom / top"),
		helpRow("esc", "clear filter / close modal"),
		helpRow("? / q / ctrl+c", "help / quit"),
		"",
		footStyle.Render("  esc close"),
	}
	return m.placeModal(rows)
}

func helpRow(k, d string) string {
	return "  " + padRight(keyStyle.Render(k), 20) + footStyle.Render(d)
}

func (m Model) renderConfirm() string {
	cf := m.confirm
	title := titleStyle.Render(fmt.Sprintf("%s — #%d", confirmTitle(cf.kind), cf.number))
	rows := []string{title, "", "  " + truncate(cf.title, m.width-8), ""}
	switch cf.kind {
	case confirmMerge:
		methods := []string{"squash", "merge", "rebase"}
		var mparts []string
		for i, name := range methods {
			s := footStyle.Render(name)
			if i == cf.mergeMethod {
				s = keyStyle.Render("[" + name + "]")
			}
			mparts = append(mparts, s)
		}
		del := footStyle.Render("[ ] delete branch")
		if cf.delBranch {
			del = keyStyle.Render("[x] delete branch")
		}
		rows = append(rows,
			"  "+footStyle.Render("method:   ")+strings.Join(mparts, "  "),
			"  "+del,
			"",
			warnStyle.Render("  This will merge the PR on GitHub."),
			footStyle.Render("  tab cycle method · space toggle delete · enter confirm · esc cancel"))
	default:
		rows = append(rows,
			warnStyle.Render("  This will change the PR on GitHub."),
			footStyle.Render("  enter confirm · esc cancel"))
	}
	if cf.err != "" {
		rows = append(rows, "", errStyle.Render("  "+cf.err))
	}
	return m.placeModal(rows)
}

func (m Model) renderPicker() string {
	title := "GROUPS"
	if m.picker.number != 0 {
		title = fmt.Sprintf("GROUPS — ASSIGN #%d", m.picker.number)
	}
	rows := []string{titleStyle.Render(title), ""}
	counts := make(map[string]int)
	for _, p := range m.prs {
		counts[m.categoryOf(p)]++
	}
	rowsList := m.pickerRows()
	for i, r := range rowsList {
		marker := "  "
		if i == m.picker.sel {
			marker = selGlyph.Render("❯")
		}
		var label string
		if r.newCat {
			label = keyStyle.Render("+ new group")
		} else {
			toggle := "▾"
			if m.collapsed[r.cat.Key] {
				toggle = "▸"
			}
			label = keyStyle.Render(toggle) + " " +
				lipgloss.NewStyle().Foreground(lipgloss.Color(cText)).Render(r.cat.Title) +
				hintDim.Render(fmt.Sprintf(" (%d)", counts[r.cat.Key]))
			if r.current {
				label += " " + okStyle.Render("(current)")
			}
		}
		rows = append(rows, marker+" "+label)
	}

	switch {
	case m.picker.deleteKey != "":
		target, fallback := m.catTitle(m.picker.deleteKey), ""
		for _, c := range m.categories() {
			if c.Key != m.picker.deleteKey {
				fallback = c.Title
				break
			}
		}
		rows = append(rows, "",
			warnStyle.Render("  Delete "+target+"?"),
			footStyle.Render("  its PRs move to "+fallback+" · y/enter confirm · n/esc cancel"))
	case m.picker.editing:
		action := "create"
		if m.picker.renameKey != "" {
			action = "rename"
		}
		rows = append(rows, "", "  "+keyStyle.Render("name:")+" "+m.picker.input.View())
		rows = append(rows, footStyle.Render("  enter "+action+" · esc back"))
	default:
		assign := ""
		if m.picker.number != 0 {
			assign = " · enter assign"
		}
		rows = append(rows, "",
			footStyle.Render("  j/k select · J/K move · space collapse"+assign),
			footStyle.Render("  r rename · n new · x delete · esc close"))
	}
	if m.picker.err != "" {
		rows = append(rows, "", errStyle.Render("  "+m.picker.err))
	}
	return m.placeModal(rows)
}

func confirmTitle(k confirmKind) string {
	switch k {
	case confirmMerge:
		return "MERGE"
	case confirmDraft:
		return "TO DRAFT"
	case confirmReady:
		return "READY FOR REVIEW"
	case confirmUpdate:
		return "UPDATE BRANCH"
	}
	return "CONFIRM"
}

func (m Model) renderError() string {
	head := errStyle.Render("PRD couldn't start")
	body := m.bootErr.Error()
	hint := ""
	if errors_IsGhMissing(m.bootErr) {
		hint = "Install it from https://cli.github.com then run: gh auth login"
	} else if errors_IsNotAuthed(m.bootErr) {
		hint = "Run: gh auth login"
	} else {
		hint = "Check that you're in a git repo, or pass --repo owner/repo"
	}
	rows := []string{head, "", errStyle.Render("  " + body), "", footStyle.Render("  " + hint), "", footStyle.Render("  q quit")}
	return m.placeModal(rows)
}

// placeModal centers a block of rows in the terminal.
func (m Model) placeModal(rows []string) string {
	contentW := 0
	for _, r := range rows {
		if w := lipgloss.Width(r); w > contentW {
			contentW = w
		}
	}
	contentW += 2
	if contentW > m.width-2 {
		contentW = m.width - 2
	}
	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(cBorder)).
		Padding(0, 1).
		Width(contentW)
	box := boxStyle.Render(strings.Join(rows, "\n"))
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

// ---------- helpers ----------
func kv(k, v string) string {
	return "  " + padRight(keyStyle.Render(k), 10) + footStyle.Render(v)
}

func reviewLine(p model.PullRequest) string {
	g, l := p.ReviewColumn()
	if l == "" {
		return footStyle.Render("none")
	}
	return colorGlyph(g).Render(g) + " " + footStyle.Render(l)
}

func mergeLine(p model.PullRequest) string {
	return footStyle.Render(p.Mergeable + " · " + firstNon(p.MergeState, "UNKNOWN"))
}

func checksSummaryLine(ci model.CISummary) string {
	if ci.Total == 0 {
		return footStyle.Render("no checks")
	}
	var parts []string
	if ci.Passing > 0 {
		parts = append(parts, okStyle.Render(fmt.Sprintf("✓ %d", ci.Passing)))
	}
	if ci.Running > 0 {
		parts = append(parts, warnStyle.Render(fmt.Sprintf("◷ %d", ci.Running)))
	}
	if ci.Failing > 0 {
		parts = append(parts, errStyle.Render(fmt.Sprintf("✕ %d", ci.Failing)))
	}
	return strings.Join(parts, " · ")
}

func labelLine(labels []string) string {
	if len(labels) == 0 {
		return footStyle.Render("—")
	}
	return footStyle.Render(strings.Join(labels, ", "))
}

func rule(width int) string {
	if width < 1 {
		width = 1
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(cBorder)).Render(strings.Repeat("─", width))
}

func relTime(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := time.Since(t)
	switch {
	case d < 0:
		return "just now"
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func truncate(s string, w int) string {
	if w < 4 {
		w = 4
	}
	return ansi.Truncate(s, w, "…")
}

func truncateURL(s string, w int) string { return truncate(s, w) }

func padRight(s string, w int) string {
	g := lipgloss.Width(s)
	if g >= w {
		return s
	}
	return s + strings.Repeat(" ", w-g)
}

func firstNon(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func errors_IsGhMissing(err error) bool {
	return err != nil && strings.Contains(err.Error(), "gh CLI not found")
}
func errors_IsNotAuthed(err error) bool {
	return err != nil && strings.Contains(err.Error(), "not authenticated")
}
