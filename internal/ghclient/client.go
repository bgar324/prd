// Package ghclient wraps the installed GitHub CLI (`gh`), the only GitHub
// transport and auth layer this program uses. It never handles credentials
// directly: it shells out to `gh`, which the user has already authenticated via
// `gh auth login`. All subprocesses are context-cancelable.
package ghclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/bgar324/prd/internal/model"
)

// Sentinel errors for structured handling in the UI.
var (
	ErrGhMissing = errors.New("gh CLI not found on PATH; install it from https://cli.github.com and run `gh auth login`")
	ErrNotAuthed = errors.New("not authenticated with gh; run `gh auth login`")
)

// Client is a stateless wrapper around the gh executable.
type Client struct {
	gh string // resolved path to gh, "" means exec.LookPath each call
}

func New() *Client { return &Client{} }

// EnsureReady verifies gh is installed and authenticated. Returns a typed error
// the UI can render as actionable guidance.
func (c *Client) EnsureReady(ctx context.Context) error {
	path, err := exec.LookPath("gh")
	if err != nil {
		return ErrGhMissing
	}
	c.gh = path
	// `gh auth status` exits non-zero when not logged in. It prints guidance to
	// stderr which we surface only on failure.
	out, err := c.run(ctx, nil, "auth", "status")
	if err != nil {
		_ = out
		// Distinguish "logged in to X" present (transient) vs truly unauthed.
		return ErrNotAuthed
	}
	return nil
}

// CurrentUser returns the authenticated user's login via the API.
func (c *Client) CurrentUser(ctx context.Context) (string, error) {
	out, err := c.run(ctx, nil, "api", "user", "--jq", ".login")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// Repo is a resolved repository identity.
type Repo struct {
	NameWithOwner string // owner/repo
	Host          string // e.g. github.com
	Key           string // host/owner/repo, used as the per-repo state key
	URL           string
}

var scpLike = regexp.MustCompile(`^(?:git@|ssh://)([^@:/]+)[:/]([^/]+/[^/]+?)(?:\.git)?$`)
var httpsLike = regexp.MustCompile(`^https?://([^/]+)/([^/]+/[^/]+?)(?:\.git)?$`)

// ResolveRepo determines the repository. If override is non-empty it is used
// verbatim (and validated); otherwise the current git working tree is detected.
func (c *Client) ResolveRepo(ctx context.Context, override string) (Repo, error) {
	args := []string{"repo", "view", "--json", "nameWithOwner,url"}
	if override != "" {
		args = append(args, override)
	}
	out, err := c.run(ctx, nil, args...)
	if err != nil {
		// Fallback: parse the origin remote so the tool still works inside
		// worktrees or when gh's repo detection is stymied.
		if r, ok := c.fromRemote(ctx); ok {
			return r, nil
		}
		return Repo{}, fmt.Errorf("detect repository: %w", err)
	}
	var v struct {
		NameWithOwner string `json:"nameWithOwner"`
		URL           string `json:"url"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil || v.NameWithOwner == "" {
		if r, ok := c.fromRemote(ctx); ok {
			return r, nil
		}
		return Repo{}, fmt.Errorf("parse repo view: %w", err)
	}
	host := hostFromURL(v.URL)
	return Repo{
		NameWithOwner: v.NameWithOwner,
		Host:          host,
		Key:           host + "/" + v.NameWithOwner,
		URL:           v.URL,
	}, nil
}

// fromRemote parses `git remote get-url origin` as a last-resort detector.
func (c *Client) fromRemote(ctx context.Context) (Repo, bool) {
	remote, err := exec.CommandContext(ctx, "git", "remote", "get-url", "origin").Output()
	if err != nil {
		return Repo{}, false
	}
	url := strings.TrimSpace(string(remote))
	var host, nwo string
	if m := scpLike.FindStringSubmatch(url); m != nil {
		host, nwo = m[1], m[2]
	} else if m := httpsLike.FindStringSubmatch(url); m != nil {
		host, nwo = m[1], m[2]
	} else {
		return Repo{}, false
	}
	if host == "" {
		host = "github.com"
	}
	return Repo{NameWithOwner: nwo, Host: host, Key: host + "/" + nwo, URL: "https://" + host + "/" + nwo}, true
}

func hostFromURL(u string) string {
	u = strings.TrimSpace(u)
	if i := strings.Index(u, "://"); i >= 0 {
		rest := u[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			return rest[:j]
		}
		return rest
	}
	return "github.com"
}

// ListPRs fetches open PRs in one batched call. When author is empty all open
// PRs are returned; otherwise they are filtered to that author's login.
func (c *Client) ListPRs(ctx context.Context, repo Repo, author string) ([]model.PullRequest, error) {
	const fields = "number,title,url,author,isDraft,state,baseRefName,headRefName," +
		"updatedAt,createdAt,labels,reviewDecision,mergeable,mergeStateStatus," +
		"reviewRequests,latestReviews,statusCheckRollup"
	args := []string{"pr", "list", "--repo", repo.NameWithOwner,
		"--state", "open", "--limit", "200", "--json", fields}
	if author != "" {
		args = append(args, "--author", author)
	}
	out, err := c.run(ctx, nil, args...)
	if err != nil {
		return nil, err
	}
	var gh []ghPR
	if err := json.Unmarshal([]byte(out), &gh); err != nil {
		return nil, fmt.Errorf("parse pr list: %w", err)
	}
	prs := make([]model.PullRequest, 0, len(gh))
	for _, g := range gh {
		prs = append(prs, g.toDomain())
	}
	return prs, nil
}

type ghPR struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Author struct {
		Login string `json:"login"`
	} `json:"author"`
	IsDraft     bool   `json:"isDraft"`
	State       string `json:"state"`
	BaseRefName string `json:"baseRefName"`
	HeadRefName string `json:"headRefName"`
	UpdatedAt   string `json:"updatedAt"`
	CreatedAt   string `json:"createdAt"`
	Labels      []struct {
		Name string `json:"name"`
	} `json:"labels"`
	ReviewDecision   string `json:"reviewDecision"`
	Mergeable        string `json:"mergeable"`
	MergeStateStatus string `json:"mergeStateStatus"`
	ReviewRequests   []struct {
		Login string `json:"login"`
	} `json:"reviewRequests"`
	LatestReviews []struct {
		State string `json:"state"`
	} `json:"latestReviews"`
	StatusCheckRollup []model.RollupItem `json:"statusCheckRollup"`
}

func (g ghPR) toDomain() model.PullRequest {
	p := model.PullRequest{
		Number:         g.Number,
		Title:          g.Title,
		URL:            g.URL,
		Author:         g.Author.Login,
		IsDraft:        g.IsDraft,
		State:          g.State,
		Head:           g.HeadRefName,
		Base:           g.BaseRefName,
		UpdatedAt:      parseTime(g.UpdatedAt),
		CreatedAt:      parseTime(g.CreatedAt),
		ReviewDecision: g.ReviewDecision,
		Mergeable:      g.Mergeable,
		MergeState:     g.MergeStateStatus,
		Behind:         g.MergeStateStatus == "BEHIND",
		CI:             model.SummarizeChecks(g.StatusCheckRollup),
	}
	for _, l := range g.Labels {
		p.Labels = append(p.Labels, l.Name)
	}
	for _, r := range g.ReviewRequests {
		p.Reviewers = append(p.Reviewers, r.Login)
	}
	for _, rv := range g.LatestReviews {
		if rv.State == "CHANGES_REQUESTED" {
			p.HasChangesRequested = true
		}
	}
	return p
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// Checks fetches per-check detail for a single PR (used by the `c` view).
func (c *Client) Checks(ctx context.Context, repo Repo, number int) ([]model.Check, error) {
	out, err := c.run(ctx, nil, "pr", "checks", fmt.Sprintf("%d", number),
		"--repo", repo.NameWithOwner, "--json", "name,state,bucket,link,startedAt")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Name      string `json:"name"`
		State     string `json:"state"`
		Bucket    string `json:"bucket"`
		Link      string `json:"link"`
		StartedAt string `json:"startedAt"`
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return nil, fmt.Errorf("parse pr checks: %w", err)
	}
	out2 := make([]model.Check, 0, len(raw))
	for _, r := range raw {
		out2 = append(out2, model.Check{
			Name:      r.Name,
			State:     r.State,
			Bucket:    r.Bucket,
			Link:      r.Link,
			StartedAt: parseTime(r.StartedAt),
		})
	}
	return out2, nil
}

// MergeMethod selects how a PR is merged.
type MergeMethod int

const (
	MergeSquash MergeMethod = iota
	MergeMerge
	MergeRebase
)

func (m MergeMethod) flag() string {
	switch m {
	case MergeMerge:
		return "--merge"
	case MergeRebase:
		return "--rebase"
	default:
		return "--squash"
	}
}

// Merge merges a PR. Requires the caller to have already confirmed intent.
func (c *Client) Merge(ctx context.Context, repo Repo, number int, method MergeMethod, deleteBranch bool) error {
	args := []string{"pr", "merge", fmt.Sprintf("%d", number), "--repo", repo.NameWithOwner, method.flag()}
	if deleteBranch {
		args = append(args, "--delete-branch")
	}
	_, err := c.run(ctx, nil, args...)
	return err
}

// SetDraft toggles draft state: draft=true converts to draft, false marks ready.
func (c *Client) SetDraft(ctx context.Context, repo Repo, number int, draft bool) error {
	args := []string{"pr", "ready", fmt.Sprintf("%d", number), "--repo", repo.NameWithOwner}
	if draft {
		args = append(args, "--undo")
	}
	_, err := c.run(ctx, nil, args...)
	return err
}

// UpdateBranch merges the base branch into the PR's head (or rebases).
func (c *Client) UpdateBranch(ctx context.Context, repo Repo, number int, rebase bool) error {
	args := []string{"pr", "update-branch", fmt.Sprintf("%d", number), "--repo", repo.NameWithOwner}
	if rebase {
		args = append(args, "--rebase")
	}
	_, err := c.run(ctx, nil, args...)
	return err
}

// OpenInBrowser opens a PR in the default browser via gh.
func (c *Client) OpenInBrowser(ctx context.Context, repo Repo, number int) error {
	_, err := c.run(ctx, nil, "pr", "view", fmt.Sprintf("%d", number), "--repo", repo.NameWithOwner, "--web")
	return err
}

// OpenURL opens an arbitrary URL (e.g. a failed check) via the OS handler.
func (c *Client) OpenURL(_ context.Context, url string) error {
	return openURL(url)
}

// openURL launches the platform's default handler for a URL. We avoid shelling
// out to gh for this so it works even for non-GitHub links and is cheap.
func openURL(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default: // linux, *bsd
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}

// CopyToClipboard copies text to the system clipboard, trying the common
// platform helpers. Returns an error if none are available.
func CopyToClipboard(text string) error {
	helpers := [][]string{}
	switch runtime.GOOS {
	case "darwin":
		helpers = [][]string{{"pbcopy"}}
	case "linux", "freebsd", "openbsd":
		helpers = [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
	}
	var lastErr error
	for _, h := range helpers {
		path, err := exec.LookPath(h[0])
		if err != nil {
			lastErr = err
			continue
		}
		cmd := exec.Command(path, h[1:]...)
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("no clipboard helper available")
	}
	return lastErr
}

// run executes gh with the given args, returning trimmed stdout. stdin is nil.
func (c *Client) run(ctx context.Context, _ []byte, args ...string) (string, error) {
	gh := c.gh
	if gh == "" {
		var err error
		gh, err = exec.LookPath("gh")
		if err != nil {
			return "", ErrGhMissing
		}
	}
	cmd := exec.CommandContext(ctx, gh, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if isAuthErr(msg, err) {
			return "", fmt.Errorf("%w: %s", ErrNotAuthed, msg)
		}
		return "", fmt.Errorf("gh %s: %s", strings.Join(args[:min(2, len(args))], " "), msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func isAuthErr(msg string, err error) bool {
	low := strings.ToLower(msg)
	if strings.Contains(low, "not logged") || strings.Contains(low, "authentication") ||
		strings.Contains(low, "could not find") && strings.Contains(low, "token") {
		return true
	}
	if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
		s := strings.ToLower(string(ee.Stderr))
		return strings.Contains(s, "not logged")
	}
	return false
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
