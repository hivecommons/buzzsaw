package recommend

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/hivecommons/buzzsaw/internal/ghrest"
)

const (
	findPerPage  = 100
	findMaxPages = 5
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

type ghIssue struct {
	Number      int             `json:"number"`
	URL         string          `json:"html_url"`
	Body        string          `json:"body"`
	PullRequest json.RawMessage `json:"pull_request"`
}

func (g *GitHubFiler) findOpen(ctx context.Context, repo, id string) (*ghIssue, error) {
	marker := Marker(id)
	c := g.client()
	for page := 1; page <= findMaxPages; page++ {
		var is []ghIssue
		path := fmt.Sprintf("repos/%s/issues?state=open&labels=%s&per_page=%d&page=%d",
			repo, url.QueryEscape(BaseLabel), findPerPage, page)
		if _, err := c.Do(ctx, http.MethodGet, path, nil, &is); err != nil {
			return nil, err
		}
		for _, item := range is {
			if item.PullRequest != nil {
				continue
			}
			if foundID, ok := ExtractID(item.Body); (ok && foundID == id) || strings.Contains(item.Body, marker) {
				return &item, nil
			}
		}
		if len(is) < findPerPage {
			break
		}
	}
	return nil, nil
}

// File creates a new issue or updates the open issue carrying is.ID's marker.
func (g *GitHubFiler) File(ctx context.Context, repo string, is Issue) (string, bool, error) {
	existing, err := g.findOpen(ctx, repo, is.ID)
	if err != nil {
		return "", false, err
	}
	c := g.client()
	if existing != nil {
		if g.DryRun {
			return existing.URL, false, nil
		}
		payload := map[string]any{"title": is.Title, "body": is.Body}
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
