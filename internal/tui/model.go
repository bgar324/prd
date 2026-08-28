package tui

import (
	"context"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/bgar324/prd/internal/ghclient"
	"github.com/bgar324/prd/internal/model"
	"github.com/bgar324/prd/internal/store"
)

// Config holds the user-supplied options that shape a session.
type Config struct {
	Repo    string        // explicit owner/repo override
	All     bool          // show all open PRs, not just mine
	Refresh time.Duration // background refresh interval
}

// mode is the top-level interaction surface. Only one is active at a time;
// modals sit above the dashboard and capture keys until dismissed.
type mode int

const (
	modeDashboard mode = iota
	modeFilter
	modeDetail
	modeChecks
	modeHelp
	modeConfirm
	modePicker
	modeError // fatal, non-recoverable (gh missing / not authed)
)

// item is one visible, categorized PR row in the flat navigation list.
type item struct {
	pr  model.PullRequest
	cat string // category key
}

// confirmKind selects which destructive action a confirm modal guards.
type confirmKind int

const (
	confirmMerge confirmKind = iota
	confirmDraft
	confirmReady
	confirmUpdate
)

type confirmState struct {
	kind        confirmKind
	number      int
	title       string
	mergeMethod int // 0 squash, 1 merge, 2 rebase
	delBranch   bool
	err         string
}

// Model is the Bubble Tea model for the whole application.
type Model struct {
	cfg Config

	// services
	client *ghclient.Client
	store  *store.State
	repo   ghclient.Repo
	user   string

	// data
	prs       []model.PullRequest
	items     []item
	selNum    int             // PR number to preserve selection across refreshes/filter
	offset    int             // vertical scroll offset of the list
	collapsed map[string]bool // group key -> collapsed for this session

	// refresh
	refreshing  bool
	lastRefresh time.Time
	refreshErr  string
	bootErr     error // fatal

	// filter
	filter      model.Filter
	filterInput textinput.Model

	// modals
	mode    mode
	checks  checksState
	confirm confirmState
	picker  pickerState
	toast   toastState

	width, height int
	ready         bool
}

type checksState struct {
	number  int
	loading bool
	err     string
	checks  []model.Check
	sel     int
}

type toastState struct {
	text string
	at   time.Time
}

type pickerState struct {
	number    int  // PR being categorized; zero when only managing groups
	sel       int  // selected row in the picker list
	editing   bool // group name input active
	renameKey string
	deleteKey string
	input     textinput.Model
	err       string
}

// --- messages ---

type tickMsg time.Time
type fetchResultMsg struct {
	prs []model.PullRequest
	err error
}
type checksResultMsg struct {
	number int
	checks []model.Check
	err    error
}
type actionResultMsg struct {
	toast   string
	err     error
	refresh bool
}

// New constructs the model. ResolveRepo and auth happen during Init so the UI
func New(cfg Config, client *ghclient.Client, st *store.State, statePath string) Model {
	m := Model{
		cfg:         cfg,
		client:      client,
		store:       st,
		mode:        modeDashboard,
		filterInput: newFilterInput(),
	}
	if cfg.Refresh <= 0 {
		m.cfg.Refresh = 25 * time.Second
	}
	return m
}

func newFilterInput() textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.CharLimit = 64
	return ti
}

// Init kicks off the first fetch and the refresh ticker.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.bootCmd(), waitForTick(m.cfg.Refresh))
}

// bootCmd resolves repo + user + first PR list. Results travel back as a
// message and are applied to the live model in Update (a value receiver here
// cannot mutate the model directly).
func (m Model) bootCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		if err := m.client.EnsureReady(ctx); err != nil {
			return bootErrMsg{err: err}
		}
		repo, err := m.client.ResolveRepo(ctx, m.cfg.Repo)
		if err != nil {
			return bootErrMsg{err: err}
		}
		user := ""
		if u, err := m.client.CurrentUser(ctx); err == nil {
			user = u
		}
		prs, err := m.client.ListPRs(ctx, repo, authorFor(user, m.cfg.All))
		return bootResultMsg{repo: repo, user: user, prs: prs, err: err}
	}
}

type bootErrMsg struct{ err error }

type bootResultMsg struct {
	repo ghclient.Repo
	user string
	prs  []model.PullRequest
	err  error
}

// waitForTick sleeps for one refresh interval then emits a tick.
func waitForTick(d time.Duration) tea.Cmd {
	return func() tea.Msg {
		time.Sleep(d)
		return tickMsg(time.Now())
	}
}

// fetchPRs runs the batched PR list query off-model (fresh copy) so the
// displayed state is never mutated mid-fetch.
func (m Model) fetch(ctx context.Context) ([]model.PullRequest, error) {
	return m.client.ListPRs(ctx, m.repo, authorFor(m.user, m.cfg.All))
}

// fetchCmd is the refresh entry point used by ticks and manual `r`.
func (m Model) fetchCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		prs, err := m.fetch(ctx)
		return fetchResultMsg{prs: prs, err: err}
	}
}

func (m Model) loadChecksCmd(number int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		ch, err := m.client.Checks(ctx, m.repo, number)
		return checksResultMsg{number: number, checks: ch, err: err}
	}
}

// authorFor picks the gh author filter: the resolved login for "my PRs", or
// empty for all PRs. Falls back to "@me" if the login couldn't be resolved.
func authorFor(user string, all bool) string {
	if all {
		return ""
	}
	if user != "" {
		return user
	}
	return "@me"
}
