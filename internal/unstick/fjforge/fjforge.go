// Package fjforge implements unstick.Forge and loop.Host on the Forgejo v1
// REST API, reusing the merge queue adapter's auth, dry-run guard and
// rate-limit handling. It is the first non-GitHub adapter: every read the
// classifier needs (open pull requests, one pull request's detail, the CI
// signals of a commit, its changed files) and the loop's writes (merge,
// comment, labels) exist on that API. Two writes the interface names have no
// v1 endpoint, and the adapter refuses them by name instead of approximating
// them: updating a pull request branch from its base and re-running a failed
// Actions run (ErrUpdateBranch, ErrRerunFailed).
package fjforge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	bzloop "github.com/hivecommons/buzzsaw/internal/loop"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forgejo"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forges"
	"github.com/hivecommons/buzzsaw/internal/unstick"
)

const (
	// perPage is the listing page size, the server cap on Forgejo.
	perPage = 50
	// Listing ceilings, in pages. The open pull request list, a pull
	// request's files and the label list stop at their cap; a repository
	// past a thousand open pull requests or 2500 changed files is beyond
	// one unstick run either way. A status listing that fills every page is
	// an error instead, so a round retries rather than classifying on a
	// partial read (the GitHub adapter errors the same way for the same
	// reason).
	maxPRPages    = 20
	maxFilePages  = 50
	maxCheckPages = 20
	maxLabelPages = 20
	// maxOutput caps the check output carried into evidence.
	maxOutput = 2000
	// labelColor is the color of a label this adapter has to create, the
	// same red the queue gives its failed marker.
	labelColor = "#e11d21"
)

// Forge is the Forgejo adapter for unstick and the loop.
type Forge struct {
	g *forgejo.Forge
}

// New wraps a queue adapter. Build that adapter with DryRun set for read-only use.
func New(g *forgejo.Forge) *Forge { return &Forge{g: g} }

// Open builds an adapter with a token from FORGEJO_TOKEN for the API root
// apiURL (for example https://git.example.com/api/v1). A readOnly adapter
// refuses every write at the transport, so a bug in the classifier or planner
// cannot change anything.
func Open(repo, apiURL string, readOnly bool) (*Forge, error) {
	if apiURL == "" {
		return nil, fmt.Errorf("forgejo needs an API base URL (-api-url or %s), for example https://host/api/v1", forges.URLEnv)
	}
	tok, err := forges.ResolveToken(forges.Forgejo, "", apiURL)
	if err != nil {
		return nil, err
	}
	return New(forgejo.New(forgejo.Config{BaseURL: apiURL, Token: tok, Repo: repo, DryRun: readOnly})), nil
}

var (
	_ unstick.Forge        = (*Forge)(nil)
	_ bzloop.Host          = (*Forge)(nil)
	_ unstick.RateReporter = (*Forge)(nil)
)

func (f *Forge) Kind() string { return "forgejo" }

// RateRemaining reports the requests left according to the latest response.
// A host with rate limiting disabled sends no headers, so the budget stays
// unknown.
func (f *Forge) RateRemaining() (int, bool) {
	b, ok := f.g.RateBudget()
	return b.Remaining, ok
}

func (f *Forge) BaseTip(ctx context.Context, base string) (string, error) {
	return f.g.BaseTip(ctx, base)
}

// prJSON is the v1 pull response as far as unstick reads it. Mergeable is a
// pointer because the host computes it asynchronously and answers null until
// it has.
type prJSON struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	HTMLURL   string    `json:"html_url"`
	Draft     bool      `json:"draft"`
	UpdatedAt time.Time `json:"updated_at"`
	Mergeable *bool     `json:"mergeable"`
	User      struct {
		Login string `json:"login"`
	} `json:"user"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Head struct {
		SHA  string `json:"sha"`
		Repo *struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"head"`
	Base struct {
		Ref  string `json:"ref"`
		Repo *struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"base"`
}

// wipPrefixes are the title prefixes Forgejo and Gitea treat as work in
// progress. The title, not a flag, is the draft mechanism there, and the
// queue holds those pull requests, so unstick must read them as drafts too:
// without this a green "WIP:" pull request would classify merge-ready and
// merge while the queue holds it.
var wipPrefixes = []string{"wip:", "draft:", "[wip]"}

func isWIP(title string) bool {
	t := strings.ToLower(title)
	for _, p := range wipPrefixes {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

func (p prJSON) pr() unstick.PR {
	out := unstick.PR{Number: p.Number, Title: p.Title, URL: p.HTMLURL, Author: p.User.Login, HeadSHA: p.Head.SHA,
		Draft: p.Draft || isWIP(p.Title), Updated: p.UpdatedAt}
	for _, l := range p.Labels {
		out.Labels = append(out.Labels, l.Name)
	}
	out.Fork = p.Head.Repo == nil || (p.Base.Repo != nil && p.Head.Repo.FullName != p.Base.Repo.FullName)
	return out
}

// paged reads every page of one listing endpoint. The v1 API pages every
// list the same way, with limit and page query parameters. A listing that
// fills every page up to maxPages stops there.
func paged[T any](ctx context.Context, g *forgejo.Forge, path string, maxPages int, extra url.Values) ([]T, error) {
	q := url.Values{"limit": {strconv.Itoa(perPage)}}
	for k, v := range extra {
		q[k] = v
	}
	var out []T
	for page := 1; page <= maxPages; page++ {
		var items []T
		q.Set("page", strconv.Itoa(page))
		if _, err := g.Request(ctx, http.MethodGet, path+"?"+q.Encode(), nil, &items); err != nil {
			return nil, err
		}
		out = append(out, items...)
		if len(items) < perPage {
			break
		}
	}
	return out, nil
}

func (f *Forge) ListOpenPRs(ctx context.Context, base string) ([]unstick.PR, error) {
	prs, err := paged[prJSON](ctx, f.g, "/pulls", maxPRPages, url.Values{"state": {"open"}})
	if err != nil {
		return nil, err
	}
	var out []unstick.PR
	for _, p := range prs {
		// The v1 listing has no base filter, and the queue's scratch pull
		// requests are open pull requests like any other, so both are
		// sorted out here, the way the queue's own listing does.
		if p.Base.Ref != base || strings.HasPrefix(p.Title, forgejo.ScratchTitle) {
			continue
		}
		out = append(out, p.pr())
	}
	return out, nil
}

// PRDetail reads one pull request including its mergeable verdict. The host
// computes that asynchronously, so a null answer is retried once. Where GitHub
// serves a mergeable_state, this API serves one bit, so the adapter maps it:
// mergeable is clean, a conflict is dirty, an answer that never settles is
// unknown (which the rules hold for a human). The states between, behind,
// unstable and blocked, do not exist here: a refusal that only shows at merge
// time, such as branch protection or required up-to-date branches, stays
// invisible until then (buzzsaw#607 records the gap).
func (f *Forge) PRDetail(ctx context.Context, number int) (unstick.PR, error) {
	var p prJSON
	for try := 0; try < 2; try++ {
		if _, err := f.g.Request(ctx, http.MethodGet, fmt.Sprintf("/pulls/%d", number), nil, &p); err != nil {
			return unstick.PR{}, err
		}
		if p.Mergeable != nil {
			break
		}
	}
	out := p.pr()
	switch {
	case p.Mergeable == nil:
		out.MergeableState = "unknown"
	case *p.Mergeable:
		out.MergeableState = "clean"
	default:
		out.MergeableState = "dirty"
	}
	return out, nil
}

// runIDRe picks the Actions run out of a status target URL, the way the
// GitHub adapter picks it out of a check run's details URL. Only Actions
// statuses carry one; external CI statuses do not, and their RunID stays 0.
var runIDRe = regexp.MustCompile(`/actions/runs/(\d+)`)

type statusJSON struct {
	Context     string `json:"context"`
	Status      string `json:"status"`
	State       string `json:"state"`
	Description string `json:"description"`
	TargetURL   string `json:"target_url"`
}

// check normalises one commit status. A warning does not block the queue's
// batch verdict, so it does not block a merge here either.
func (s statusJSON) check() unstick.Check {
	state := s.Status
	if state == "" {
		state = s.State
	}
	c := unstick.Check{Name: s.Context, Conclusion: unstick.CheckPending, Output: s.Description}
	switch state {
	case "success", "warning":
		c.Conclusion = unstick.CheckSuccess
	case "failure", "error":
		c.Conclusion = unstick.CheckFailure
	}
	if len(c.Output) > maxOutput {
		c.Output = c.Output[:maxOutput]
	}
	if m := runIDRe.FindStringSubmatch(s.TargetURL); m != nil {
		c.RunID, _ = strconv.ParseInt(m[1], 10, 64)
	}
	return c
}

// statusPage reads one page of a commit's combined status listing. full
// reports a full page, which means another page may exist.
func (f *Forge) statusPage(ctx context.Context, sha string, page int) ([]statusJSON, bool, error) {
	var cs struct {
		Statuses []statusJSON `json:"statuses"`
	}
	q := url.Values{"limit": {strconv.Itoa(perPage)}}
	q.Set("page", strconv.Itoa(page))
	if _, err := f.g.Request(ctx, http.MethodGet, "/commits/"+sha+"/status?"+q.Encode(), nil, &cs); err != nil {
		return nil, false, err
	}
	return cs.Statuses, len(cs.Statuses) == perPage, nil
}

// Checks reads the combined commit status of one commit. On Forgejo that one
// listing serves every CI signal, external systems and Forgejo Actions
// alike, because Actions reports each job as a commit status whose target URL
// names the run. The listing is read to its end: a failure or a still-running
// status past the first page must stay visible to the rules, and filling
// every page up to maxCheckPages is an error, not a truncated list, so the
// round reports it and retries instead of classifying on a partial read.
func (f *Forge) Checks(ctx context.Context, sha string) ([]unstick.Check, error) {
	var out []unstick.Check
	for page := 1; ; page++ {
		statuses, full, err := f.statusPage(ctx, sha, page)
		if err != nil {
			return nil, err
		}
		for _, s := range statuses {
			out = append(out, s.check())
		}
		if !full {
			return out, nil
		}
		if page >= maxCheckPages {
			return nil, fmt.Errorf("forgejo: status listing of %s filled all %d pages", sha, maxCheckPages)
		}
	}
}

type fileJSON struct {
	Filename string `json:"filename"`
}

// Files lists the paths one pull request changes, the same endpoint and page
// shape the PR source for the Tekton adapter reads.
func (f *Forge) Files(ctx context.Context, number int) ([]string, error) {
	fs, err := paged[fileJSON](ctx, f.g, fmt.Sprintf("/pulls/%d/files", number), maxFilePages, nil)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(fs))
	for i, x := range fs {
		out[i] = x.Filename
	}
	return out, nil
}

// ErrUpdateBranch is what UpdateBranch returns. The v1 API has no endpoint
// that updates a pull request branch from its base. Building one on the
// queue's scratch pull requests would write a merge commit onto the author's
// branch through a pull request they never opened, which is not buzzsaw's
// call to make, so the action is refused by name instead of approximated
// (buzzsaw#607 records the gap).
var ErrUpdateBranch = errors.New("forgejo: the v1 API has no update-branch endpoint, so update-branch is not served on this forge")

// ErrRerunFailed is what RerunFailed returns. The v1 API exposes no way to
// re-run a failed Actions run. The run id is still read from each status's
// target URL and carried in the evidence, so an endpoint can be wired in the
// moment the host grows one (buzzsaw#607 records the gap).
var ErrRerunFailed = errors.New("forgejo: the v1 API has no endpoint to re-run an Actions run, so rerun-failed is not served on this forge")

// UpdateBranch refuses: see ErrUpdateBranch.
func (f *Forge) UpdateBranch(ctx context.Context, number int, expectedHead string) error {
	return ErrUpdateBranch
}

// RerunFailed refuses: see ErrRerunFailed.
func (f *Forge) RerunFailed(ctx context.Context, runID int64) error {
	return ErrRerunFailed
}

// Merge lands the pull request only if its head is still expectedHead. The
// v1 merge call carries no expected head the way GitHub's does, so the guard
// is a fresh read of the pull request immediately before it: a push between
// that read and the merge call itself can still slip through, and buzzsaw#607
// records that gap. Apply re-reads and re-classifies before this too.
func (f *Forge) Merge(ctx context.Context, number int, expectedHead, method string) error {
	var p prJSON
	if _, err := f.g.Request(ctx, http.MethodGet, fmt.Sprintf("/pulls/%d", number), nil, &p); err != nil {
		return err
	}
	if p.Head.SHA != expectedHead {
		return errors.New("head moved since the recommendation, re-run unstick")
	}
	_, err := f.g.Request(ctx, http.MethodPost, fmt.Sprintf("/pulls/%d/merge", number), map[string]string{"Do": method}, nil)
	return err
}

func (f *Forge) Comment(ctx context.Context, number int, body string) error {
	return f.g.Comment(ctx, number, body)
}

type labelJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// labelID resolves a label name to its id, creating the label when create is
// set. Labels are addressed by id on this API, not by name.
func (f *Forge) labelID(ctx context.Context, name string, create bool) (int64, bool, error) {
	ls, err := paged[labelJSON](ctx, f.g, "/labels", maxLabelPages, nil)
	if err != nil {
		return 0, false, err
	}
	for _, l := range ls {
		if l.Name == name {
			return l.ID, true, nil
		}
	}
	if !create {
		return 0, false, nil
	}
	var l labelJSON
	if _, err := f.g.Request(ctx, http.MethodPost, "/labels", map[string]string{"name": name, "color": labelColor}, &l); err != nil {
		return 0, false, err
	}
	return l.ID, true, nil
}

// AddLabel adds one label to a pull request, creating the label first when
// the repository does not have it, the way the queue creates its failed
// marker on first use.
func (f *Forge) AddLabel(ctx context.Context, number int, label string) error {
	id, ok, err := f.labelID(ctx, label, true)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("forgejo: label %q has no id", label)
	}
	_, err = f.g.Request(ctx, http.MethodPost, fmt.Sprintf("/issues/%d/labels", number), map[string][]int64{"labels": {id}}, nil)
	return err
}

// RemoveLabel removes one label from a pull request. A label that is already
// gone, from the pull request or from the repository, is not an error.
func (f *Forge) RemoveLabel(ctx context.Context, number int, label string) error {
	id, ok, err := f.labelID(ctx, label, false)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	status, err := f.g.Request(ctx, http.MethodDelete, fmt.Sprintf("/issues/%d/labels/%d", number, id), nil, nil)
	if err != nil && status == http.StatusNotFound {
		return nil
	}
	return err
}
