package ghactions

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/hivecommons/buzzsaw/internal/ci"
)

const (
	// maxArtifactPages is GitHub's 1000-result ceiling on the artifact list.
	maxArtifactPages = 10
	// ArtifactRunLookupsEnv caps how many run-metadata reads one ListArtifacts
	// makes to name the workflow of artifacts whose run was not in the PR run list.
	ArtifactRunLookupsEnv     = "BUZZSAW_ARTIFACT_RUN_LOOKUPS"
	defaultArtifactRunLookups = 50
)

type apiArtifact struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	SizeInBytes int64     `json:"size_in_bytes"`
	Expired     bool      `json:"expired"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	WorkflowRun struct {
		ID int64 `json:"id"`
	} `json:"workflow_run"`
}

func artifactRunLookups() int {
	n, err := strconv.Atoi(os.Getenv(ArtifactRunLookupsEnv))
	if err != nil || n < 0 {
		return defaultArtifactRunLookups
	}
	return n
}

// ListArtifacts implements ci.ArtifactSource with GET /actions/artifacts.
// GitHub lists artifacts newest first, so paging stops at the first page that
// falls entirely before the window.
func (a *Adapter) ListArtifacts(ctx context.Context, q ci.Query) ([]ci.Artifact, error) {
	pages := q.MaxPages
	if pages <= 0 {
		pages = defaultPages
	}
	var out []ci.Artifact
	var d struct {
		Artifacts []apiArtifact `json:"artifacts"`
	}
	for page := 1; page <= min(pages, maxArtifactPages); page++ {
		d.Artifacts = nil
		if err := a.api.Get(ctx, fmt.Sprintf("repos/%s/actions/artifacts?per_page=%d&page=%d", a.repo, perPage, page), &d); err != nil {
			return nil, err
		}
		// allOlder: every artifact on this page predates the window, so later pages do too.
		allOlder := len(d.Artifacts) > 0 && !q.Since.IsZero()
		for _, x := range d.Artifacts {
			if x.CreatedAt.Before(q.Since) {
				continue
			}
			allOlder = false
			if !q.Until.IsZero() && x.CreatedAt.After(q.Until) {
				continue
			}
			out = append(out, ci.Artifact{Name: x.Name, RunID: x.WorkflowRun.ID, SizeBytes: x.SizeInBytes, CreatedAt: x.CreatedAt, ExpiresAt: x.ExpiresAt, Expired: x.Expired})
		}
		if len(d.Artifacts) < perPage || allOlder {
			break
		}
	}
	if err := a.nameWorkflows(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// nameWorkflows fills Artifact.Workflow from runs seen by ListRuns, then from
// cached or fetched run metadata, up to the lookup budget. Runs past the
// budget keep an empty workflow name.
func (a *Adapter) nameWorkflows(ctx context.Context, arts []ci.Artifact) error {
	budget := artifactRunLookups()
	for i := range arts {
		id := arts[i].RunID
		if id == 0 {
			continue
		}
		if v, ok := a.runNames.Load(id); ok {
			arts[i].Workflow, _ = v.(string)
			continue
		}
		key := fmt.Sprintf("run/%s/%d", a.repo, id)
		var name string
		if !a.cache.Load(key, &name) {
			if budget <= 0 {
				continue
			}
			budget--
			var d struct {
				Name string `json:"name"`
			}
			if err := a.api.Get(ctx, fmt.Sprintf("repos/%s/actions/runs/%d", a.repo, id), &d); err != nil {
				return fmt.Errorf("run %d for artifact %q: %w", id, arts[i].Name, err)
			}
			name = d.Name
			a.cache.Save(key, name)
		}
		a.runNames.Store(id, name)
		arts[i].Workflow = name
	}
	return nil
}
