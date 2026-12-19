// Package ci defines the normalized pipeline model and the Adapter interface.
// Core packages (measure, diagnose) depend only on this package, never on a
// specific CI system, so a Tekton adapter can be added without touching them.
package ci

import (
	"context"
	"time"
)

// Conclusions used across adapters. Adapters map native states onto these.
const (
	ConclusionSuccess   = "success"
	ConclusionFailure   = "failure"
	ConclusionCancelled = "cancelled"
	ConclusionSkipped   = "skipped"
)

const secondsPerMinute = 60

// Job is one unit of runner work (a GitHub job, a Tekton TaskRun).
type Job struct {
	Name        string    `json:"name"`
	Conclusion  string    `json:"conclusion"`
	CreatedAt   time.Time `json:"created_at"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"`
	// Status is the native state (queued, in_progress, completed); empty when unknown.
	Status string `json:"status,omitempty"`
	// Labels are the runs-on labels the job asked for; they name the runner pool.
	Labels []string `json:"labels,omitempty"`
}

// Job states reported in Job.Status.
const (
	StatusQueued     = "queued"
	StatusInProgress = "in_progress"
)

// Ran reports whether the job consumed runner time.
func (j Job) Ran() bool {
	return j.Conclusion != ConclusionSkipped && !j.StartedAt.IsZero() && !j.CompletedAt.IsZero()
}

// Minutes is the runner minutes consumed, zero when the job did not run.
func (j Job) Minutes() float64 {
	if !j.Ran() {
		return 0
	}
	return j.CompletedAt.Sub(j.StartedAt).Seconds() / secondsPerMinute
}

// QueueSeconds is the wait between creation and start, never negative.
func (j Job) QueueSeconds() (float64, bool) {
	if j.Conclusion == ConclusionSkipped || j.CreatedAt.IsZero() || j.StartedAt.IsZero() {
		return 0, false
	}
	return max(0, j.StartedAt.Sub(j.CreatedAt).Seconds()), true
}

// PRRef links a run to a pull request.
type PRRef struct {
	Number  int    `json:"number"`
	BaseRef string `json:"base_ref"`
}

// Run is one pipeline execution for a head SHA (a workflow run, a PipelineRun).
type Run struct {
	ID         int64     `json:"id"`
	Workflow   string    `json:"workflow"`
	Conclusion string    `json:"conclusion"`
	HeadSHA    string    `json:"head_sha"`
	Attempt    int       `json:"attempt"`
	CreatedAt  time.Time `json:"created_at"`
	PRs        []PRRef   `json:"prs"`
	Jobs       []Job     `json:"jobs"`
}

// Query bounds a ListRuns call.
type Query struct {
	Since    time.Time
	Until    time.Time
	Branch   string // base branch of the PR; empty means any
	MaxPages int
	// JobBudget overrides the per-refresh job-fetch budget when non-nil; 0 uses run-level timing only.
	JobBudget *int
}

// PullRequest is the merge state of a PR.
type PullRequest struct {
	Number int  `json:"number"`
	Merged bool `json:"merged"`
}

// Adapter reads pipeline history for one repository (or namespace).
type Adapter interface {
	// Name identifies the backend, for example "github-actions".
	Name() string
	// Repo is the repository or namespace the adapter is bound to.
	Repo() string
	// ListRuns returns completed PR-triggered runs with their jobs.
	ListRuns(ctx context.Context, q Query) ([]Run, error)
	// PullRequest returns merge state for a PR.
	PullRequest(ctx context.Context, number int) (PullRequest, error)
	// PullRequestFiles returns the paths changed by a PR.
	PullRequestFiles(ctx context.Context, number int) ([]string, error)
}

// PendingInfo describes a PendingRuns read.
type PendingInfo struct {
	// QueuedRuns and InProgressRuns are the run counts the API reports.
	QueuedRuns     int
	InProgressRuns int
	// Truncated is set when more runs were pending than were read with jobs.
	Truncated bool
}

// PendingSource is an optional Adapter capability: runs that have not
// finished, with their jobs, so queued work that has not started yet is seen.
// budget caps the per-run job reads.
type PendingSource interface {
	PendingRuns(ctx context.Context, budget int) ([]Run, PendingInfo, error)
}

// TimingEstimator is an optional Adapter capability: how many runs in the last
// ListRuns were timed by run-level estimate instead of per job.
type TimingEstimator interface {
	EstimatedRuns() int
}

// MergeCounter is an optional Adapter capability: the number of PRs merged in
// the query window, regardless of whether any run was attributed to them.
type MergeCounter interface {
	MergedPRCount(ctx context.Context, q Query) (int, error)
}

// MergedPR is a PR merged in the query window.
type MergedPR struct {
	Number    int       `json:"number"`
	CreatedAt time.Time `json:"created_at"`
	MergedAt  time.Time `json:"merged_at"`
}

// MergeLister is an optional Adapter capability: the PRs merged in the query
// window with their open and merge times.
type MergeLister interface {
	MergedPRs(ctx context.Context, q Query) ([]MergedPR, error)
}

const hoursPerDay = 24

// Artifact is one uploaded pipeline artifact with its retention window.
// Workflow is empty when the adapter could not resolve the producing run.
type Artifact struct {
	Name      string    `json:"name"`
	Workflow  string    `json:"workflow,omitempty"`
	RunID     int64     `json:"run_id"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Expired   bool      `json:"expired"`
}

// RetentionDays is the retention window the artifact was uploaded with, zero
// when either timestamp is unknown.
func (a Artifact) RetentionDays() float64 {
	if a.CreatedAt.IsZero() || a.ExpiresAt.IsZero() || a.ExpiresAt.Before(a.CreatedAt) {
		return 0
	}
	return a.ExpiresAt.Sub(a.CreatedAt).Hours() / hoursPerDay
}

// ArtifactSource is an optional Adapter capability: the artifacts uploaded in
// the query window, from every run, not only PR-triggered ones.
type ArtifactSource interface {
	ListArtifacts(ctx context.Context, q Query) (ArtifactList, error)
}

// ArtifactList is the artifacts in a query window. Truncated is set when the
// source stopped at its listing ceiling with newer-first pages still full, so
// the oldest part of the window is missing and totals are a lower bound.
type ArtifactList struct {
	Artifacts []Artifact
	Truncated bool
}

// CheckRun is the latest result of one CI check on a head. A zero CompletedAt
// means it is still running.
type CheckRun struct {
	Name        string    `json:"name"`
	Conclusion  string    `json:"conclusion"`
	CompletedAt time.Time `json:"completed_at"`
}

// ReviewEvent is one reviewer perspective event on a PR head. Kind is
// ReviewDone for a posted verdict or comment, ReviewStarted for a start of
// review timestamp. Events read from comments are always ReviewDone.
type ReviewEvent struct {
	HeadSHA string    `json:"head_sha"`
	Kind    string    `json:"kind"`
	At      time.Time `json:"at"`
}

// Review event kinds.
const (
	ReviewStarted = "started"
	ReviewDone    = "done"
)

// ReviewSource is an optional Adapter capability: read-only CI check results
// per head and reviewer events per PR, used for reviewer time.
type ReviewSource interface {
	// CheckRuns returns the latest check runs on a head commit.
	CheckRuns(ctx context.Context, sha string) ([]CheckRun, error)
	// ReviewEvents returns reviewer events on a PR, for every head.
	ReviewEvents(ctx context.Context, number int) ([]ReviewEvent, error)
}
