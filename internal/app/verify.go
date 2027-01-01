package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hivecommons/buzzsaw/internal/ghactions"
	"github.com/hivecommons/buzzsaw/internal/ghrest"
	"github.com/hivecommons/buzzsaw/internal/measure"
	"github.com/hivecommons/buzzsaw/internal/recommend"
	"github.com/hivecommons/buzzsaw/internal/stats"
)

const verifyDecimals = 2

// Verifier implements recommend.Verifier by measuring post-merge CI cost and
// comparing it against a baseline window or explicit baseline.
type Verifier struct {
	Source         Source
	Now            time.Time
	Baseline       float64
	BaselineSince  string
	BaselineUntil  string
	ExpectedSaving float64
	IssueAPIURL    string
	IssueToken     string
}

var _ recommend.Verifier = (*Verifier)(nil)

type verifyIssue struct {
	Body        string          `json:"body"`
	ClosedAt    *time.Time      `json:"closed_at"`
	PullRequest json.RawMessage `json:"pull_request"`
}

func (v *Verifier) lookupIssue(ctx context.Context, repo, id string) (*verifyIssue, error) {
	tok := v.IssueToken
	if tok == "" {
		var err error
		tok, err = ghactions.Token()
		if err != nil {
			return nil, err
		}
	}
	baseURL := v.IssueAPIURL
	if baseURL == "" {
		baseURL = v.Source.forgeURL()
	}
	if baseURL == "" {
		baseURL = ghrest.DefaultBaseURL
	}
	c := &ghrest.Client{BaseURL: baseURL, Token: tok, Budget: ghactions.DefaultBudget}
	marker := recommend.Marker(id)
	for page := 1; page <= issueMaxPage; page++ {
		var is []verifyIssue
		path := fmt.Sprintf("repos/%s/issues?labels=%s&state=all&sort=updated&per_page=%d&page=%d",
			repo, url.QueryEscape(issueLabel), issuePerPage, page)
		if _, err := c.Do(ctx, http.MethodGet, path, nil, &is); err != nil {
			return nil, err
		}
		for _, item := range is {
			if item.PullRequest != nil {
				continue
			}
			if foundID, ok := recommend.ExtractID(item.Body); (ok && foundID == id) || strings.Contains(item.Body, marker) {
				return &item, nil
			}
		}
		if len(is) < issuePerPage {
			break
		}
	}
	return nil, nil
}

// Verify re-measures runner minutes per head after a fix landed and compares
// against the baseline.
func (v *Verifier) Verify(ctx context.Context, repo, id string, minHeads int) (recommend.Verification, error) {
	if id == "" {
		return recommend.Verification{}, fmt.Errorf("verify: recommendation --id is required")
	}
	if minHeads <= 0 {
		minHeads = recommend.MinVerifyHeads
	}
	src := v.Source
	if src.Repo == "" {
		src.Repo = repo
	}
	now := v.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	expectedSaving := v.ExpectedSaving
	if src.Adapter == nil && src.githubBacked() && (src.Since == "" || expectedSaving <= 0) {
		if iss, err := v.lookupIssue(ctx, src.Repo, id); err == nil && iss != nil {
			if src.Since == "" && iss.ClosedAt != nil {
				src.Since = iss.ClosedAt.UTC().Format(time.RFC3339)
			}
			if expectedSaving <= 0 {
				if est, ok := recommend.ExtractEstimatedSaving(iss.Body); ok {
					expectedSaving = est
				}
			}
		}
	}
	ad, afterRuns, afterSince, afterUntil, err := src.Fetch(ctx, now)
	if err != nil {
		return recommend.Verification{}, err
	}
	afterRep, err := measure.Compute(ctx, afterRuns, ad, measure.Options{MinSamples: src.MinSamples})
	if err != nil {
		return recommend.Verification{}, err
	}
	afterPerHead := stats.Round(afterRep.MinutesPerHead, verifyDecimals)

	var baselinePerHead float64
	if v.Baseline > 0 {
		baselinePerHead = stats.Round(v.Baseline, verifyDecimals)
	} else {
		baseSince, baseUntil, err := v.baselineWindow(afterSince, afterUntil)
		if err != nil {
			return recommend.Verification{}, err
		}
		baseSrc := src
		baseSrc.Since = baseSince.UTC().Format(time.RFC3339)
		baseSrc.Until = baseUntil.UTC().Format(time.RFC3339)
		baseRep, err := Measure(ctx, baseSrc, now)
		if err != nil {
			return recommend.Verification{}, err
		}
		baselinePerHead = stats.Round(baseRep.MinutesPerHead, verifyDecimals)
	}

	insufficient := afterRep.Heads < minHeads
	saving := stats.Round(baselinePerHead-afterPerHead, verifyDecimals)
	var meets bool
	if !insufficient {
		if expectedSaving > 0 {
			meets = saving >= expectedSaving
		} else {
			meets = saving > 0
		}
	}
	return recommend.Verification{
		ID:               id,
		HeadsMeasured:    afterRep.Heads,
		MeasuredSaving:   saving,
		BaselinePerHead:  baselinePerHead,
		AfterPerHead:     afterPerHead,
		MeetsAcceptance:  meets,
		InsufficientData: insufficient,
	}, nil
}

func parseOptionalTime(raw string, fallback time.Time) (time.Time, error) {
	if raw == "" {
		return fallback, nil
	}
	return ParseTime(raw)
}

func (v *Verifier) baselineWindow(afterSince, afterUntil time.Time) (time.Time, time.Time, error) {
	if v.BaselineSince == "" && v.BaselineUntil == "" {
		dur := afterUntil.Sub(afterSince)
		return afterSince.Add(-dur), afterSince, nil
	}
	until, err := parseOptionalTime(v.BaselineUntil, afterSince)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	since, err := parseOptionalTime(v.BaselineSince, until.Add(-DefaultWindow))
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if !since.Before(until) {
		return time.Time{}, time.Time{}, fmt.Errorf("--baseline-since %s must be before --baseline-until %s", since.Format(time.RFC3339), until.Format(time.RFC3339))
	}
	return since, until, nil
}
