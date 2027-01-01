package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hivecommons/buzzsaw/internal/ghactions"
	"github.com/hivecommons/buzzsaw/internal/ghrest"
	"github.com/hivecommons/buzzsaw/internal/measure"
	"github.com/hivecommons/buzzsaw/internal/recommend"
	"github.com/hivecommons/buzzsaw/internal/stats"
)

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

// lookupIssue finds the labeled issue carrying id's marker. The token is
// resolved for the API root the client targets (the source's --api-url on a
// GitHub-backed source, so a GitHub Enterprise root is not handed a
// github.com credential), mirroring capacityForge.
func (v *Verifier) lookupIssue(ctx context.Context, repo, id string) (*recommend.LabeledIssue, error) {
	tok := v.IssueToken
	baseURL := v.IssueAPIURL
	if baseURL == "" && v.Source.githubBacked() {
		baseURL = v.Source.forgeURL()
	}
	if baseURL == "" {
		baseURL = ghrest.DefaultBaseURL
	}
	if tok == "" {
		var err error
		tok, err = ghactions.TokenForURL(baseURL)
		if err != nil {
			return nil, err
		}
	}
	c := &ghrest.Client{BaseURL: baseURL, Token: tok, Budget: ghactions.DefaultBudget}
	return recommend.FindIssue(ctx, c, repo, id)
}

// notPlannedReason is GitHub's state_reason for an issue closed as wontfix.
const notPlannedReason = "not_planned"

// defaultWindowNote says the after window is the source default rather than
// the window since the merge, so a verdict over it reads as ungrounded.
const defaultWindowNote = "the after window falls back to the default window, not the window since the merge"

// seedFromIssue seeds a missing --since and expected saving from the labeled
// issue a lookup returned. The lookup is best effort: every outcome that
// leaves the since window unset or the expected saving unknown reports
// itself in notes, so a verdict never looks more grounded than the window it
// was measured over.
func seedFromIssue(since string, expectedSaving float64, iss *recommend.LabeledIssue, lookupErr error) (string, float64, []string) {
	var notes []string
	switch {
	case lookupErr != nil:
		notes = append(notes, "issue lookup failed: "+lookupErr.Error())
	case iss == nil:
		notes = append(notes, "no labeled issue carries the marker for this recommendation")
	default:
		if since == "" {
			switch {
			case iss.ClosedAt != nil && iss.StateReason == notPlannedReason:
				// A wontfix close is not a merge, so its time is no
				// after-window start.
				notes = append(notes, "the labeled issue was closed as not planned, so the fix has not merged")
			case iss.ClosedAt != nil:
				since = iss.ClosedAt.UTC().Format(time.RFC3339)
			default:
				notes = append(notes, "the labeled issue is still open, so the fix has not merged")
			}
		}
		if expectedSaving <= 0 {
			if est, ok := recommend.ExtractEstimatedSaving(iss.Body); ok {
				expectedSaving = est
			}
		}
	}
	if since == "" {
		notes = append(notes, defaultWindowNote)
	}
	return since, expectedSaving, notes
}

// Verify re-measures runner minutes per head after a fix landed and compares
// against the baseline. A verdict needs the minimum heads in both windows:
// an after window below it is thin, and a baseline window below it leaves
// MinutesPerHead unmeasured, so both report insufficient data instead of a
// pass or fail.
func (v *Verifier) Verify(ctx context.Context, repo, id string, minHeads int) (recommend.Verification, error) {
	if id == "" {
		return recommend.Verification{}, errors.New("recommendation --id is required")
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
	var notes []string
	expectedSaving := v.ExpectedSaving
	if src.Adapter == nil && src.githubBacked() && (src.Since == "" || expectedSaving <= 0) {
		iss, lookupErr := v.lookupIssue(ctx, src.Repo, id)
		src.Since, expectedSaving, notes = seedFromIssue(src.Since, expectedSaving, iss, lookupErr)
	}
	ad, afterRuns, afterSince, afterUntil, err := src.Fetch(ctx, now)
	if err != nil {
		return recommend.Verification{}, err
	}
	afterRep, err := measure.Compute(ctx, afterRuns, ad, measure.Options{MinSamples: src.MinSamples})
	if err != nil {
		return recommend.Verification{}, err
	}
	afterPerHead := stats.Round(afterRep.MinutesPerHead, roundDecimals)

	var baselinePerHead float64
	baselineHeads := 0
	insufficient := afterRep.Heads < minHeads
	if v.Baseline > 0 {
		baselinePerHead = stats.Round(v.Baseline, roundDecimals)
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
		baselinePerHead = stats.Round(baseRep.MinutesPerHead, roundDecimals)
		baselineHeads = baseRep.Heads
		// A measured baseline below the minimum heads leaves MinutesPerHead
		// ungrounded (an empty window reports 0), so it withholds the
		// verdict like a thin after window; an explicit --baseline carries
		// no heads and is not gated.
		insufficient = insufficient || baselineHeads < minHeads
	}
	saving := stats.Round(baselinePerHead-afterPerHead, roundDecimals)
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
		BaselineHeads:    baselineHeads,
		MeasuredSaving:   saving,
		BaselinePerHead:  baselinePerHead,
		AfterPerHead:     afterPerHead,
		MeetsAcceptance:  meets,
		InsufficientData: insufficient,
		Notes:            notes,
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
