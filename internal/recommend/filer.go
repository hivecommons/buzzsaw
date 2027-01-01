package recommend

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/hivecommons/buzzsaw/internal/ghrest"
)

const (
	scanPerPage  = 100
	scanMaxPages = 5
)

// GitHubFiler implements Filer against the GitHub REST API via ghrest.
type GitHubFiler struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
	Budget  ghrest.BudgetObserver
	DryRun  bool
}

var _ Filer = (*GitHubFiler)(nil)

// NewGitHubFiler builds a Filer targeting apiURL (empty defaults to
// https://api.github.com).
func NewGitHubFiler(apiURL, token string) *GitHubFiler {
	if apiURL == "" {
		apiURL = ghrest.DefaultBaseURL
	}
	return &GitHubFiler{BaseURL: apiURL, Token: token}
}

func (g *GitHubFiler) client() *ghrest.Client {
	return &ghrest.Client{BaseURL: g.BaseURL, Token: g.Token, HTTP: g.HTTP, Budget: g.Budget}
}

// ghIssue is the slice of a created or updated issue File reads back.
type ghIssue struct {
	Number int    `json:"number"`
	URL    string `json:"html_url"`
}

// LabeledIssue is one BaseLabel-labeled issue found by FindIssue.
type LabeledIssue struct {
	Number int    `json:"number"`
	URL    string `json:"html_url"`
	Body   string `json:"body"`
	State  string `json:"state"`
	// StateReason is GitHub's close reason: completed, not_planned or
	// reopened; empty on forges that do not report one.
	StateReason string          `json:"state_reason"`
	ClosedAt    *time.Time      `json:"closed_at"`
	PullRequest json.RawMessage `json:"pull_request"`
}

// FindIssue scans a repository's BaseLabel-labeled issues, open and closed,
// newest updated first, and returns the one carrying id's dedupe marker.
// Pull requests are skipped. At most scanMaxPages pages are read, so an issue
// updated longer ago than that many pages is not found; nil means no labeled
// issue carries the marker. File and verify share this scan, so an issue
// found for filing is the same one found for verification.
func FindIssue(ctx context.Context, c *ghrest.Client, repo, id string) (*LabeledIssue, error) {
	marker := Marker(id)
	for page := 1; page <= scanMaxPages; page++ {
		var is []LabeledIssue
		path := fmt.Sprintf("repos/%s/issues?labels=%s&state=all&sort=updated&per_page=%d&page=%d",
			repo, url.QueryEscape(BaseLabel), scanPerPage, page)
		if _, err := c.Do(ctx, http.MethodGet, path, nil, &is); err != nil {
			return nil, err
		}
		for i := range is {
			item := &is[i]
			if item.PullRequest != nil {
				continue
			}
			if foundID, ok := ExtractID(item.Body); (ok && foundID == id) || strings.Contains(item.Body, marker) {
				return item, nil
			}
		}
		if len(is) < scanPerPage {
			break
		}
	}
	return nil, nil
}

// File creates a new issue or updates the issue carrying is.ID's marker,
// reopening it when it was closed: a recommendation that still fires keeps
// its issue open instead of being filed twice.
func (g *GitHubFiler) File(ctx context.Context, repo string, is Issue) (string, bool, error) {
	existing, err := FindIssue(ctx, g.client(), repo, is.ID)
	if err != nil {
		return "", false, err
	}
	c := g.client()
	if existing != nil {
		if g.DryRun {
			return existing.URL, false, nil
		}
		payload := map[string]any{"title": is.Title, "body": is.Body}
		if existing.State == "closed" {
			payload["state"] = "open"
		}
		var out ghIssue
		if _, err := c.Do(ctx, http.MethodPatch, fmt.Sprintf("repos/%s/issues/%d", repo, existing.Number), payload, &out); err != nil {
			return "", false, err
		}
		if out.URL != "" {
			return out.URL, false, nil
		}
		return existing.URL, false, nil
	}
	if g.DryRun {
		return "", true, nil
	}
	labels := ensureBaseLabel(is.Labels)
	payload := map[string]any{"title": is.Title, "body": is.Body, "labels": labels}
	var out ghIssue
	if _, err := c.Do(ctx, http.MethodPost, "repos/"+repo+"/issues", payload, &out); err != nil {
		return "", false, err
	}
	return out.URL, true, nil
}

func ensureBaseLabel(labels []string) []string {
	if slices.Contains(labels, BaseLabel) {
		return labels
	}
	out := make([]string, 0, len(labels)+1)
	out = append(out, BaseLabel)
	out = append(out, labels...)
	return out
}
