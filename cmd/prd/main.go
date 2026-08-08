// Command prd is a lightweight, continuously-updating terminal dashboard for the
// GitHub pull requests you care about. It uses the installed `gh` CLI as its
// only GitHub transport and persists personal categories to local JSON.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/bgar324/prd/internal/ghclient"
	"github.com/bgar324/prd/internal/store"
	"github.com/bgar324/prd/internal/tui"
)

func main() {
	repo := flag.String("repo", "", "GitHub repository as owner/repo (default: auto-detect from git working tree)")
	all := flag.Bool("all", false, "show all open PRs in the repo, not just mine")
	refresh := flag.Duration("refresh", 25*time.Second, "background refresh interval (e.g. 15s, 1m)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "prd — a personal GitHub PR dashboard")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage:")
		fmt.Fprintln(os.Stderr, "  prd                              dashboard for the current repo (my PRs)")
		fmt.Fprintln(os.Stderr, "  prd --repo owner/repo            choose a repository explicitly")
		fmt.Fprintln(os.Stderr, "  prd --all                        show all open PRs")
		fmt.Fprintln(os.Stderr, "  prd --refresh 15s                set the refresh interval")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Prerequisites:")
		fmt.Fprintln(os.Stderr, "  gh CLI installed and authenticated via: gh auth login")
		flag.PrintDefaults()
	}
	flag.Parse()

	statePath, err := resolveStatePath()
	if err != nil {
		fatal("could not resolve config directory: %v", err)
	}
	st, err := store.Load(statePath)
	if err != nil {
		// Malformed state is non-fatal: warn and continue with empty state.
		fmt.Fprintf(os.Stderr, "prd: warning: %v (starting with empty state)\n", err)
		st, _ = store.Load(statePath) // returns empty on missing file
	}

	client := ghclient.New()
	m := tui.New(tui.Config{Repo: *repo, All: *all, Refresh: *refresh}, client, st, statePath)

	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fatal("could not start UI: %v", err)
	}
}

// resolveStatePath returns the per-user state file under the OS config dir:
//
//	$XDG_CONFIG_HOME/prd/state.json   (Linux)
//	~/Library/Application Support/prd/state.json   (macOS)
func resolveStatePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "prd", "state.json"), nil
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "prd: "+format+"\n", args...)
	os.Exit(1)
}
