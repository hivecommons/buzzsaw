// Package ghtoken is the one GitHub token-resolution contract shared by every
// buzzsaw component that calls the GitHub API: the Actions adapter behind
// measure, diagnose, unstick, loop and serve (internal/ghactions) and the
// merge queue's GitHub forge behind queue run, queue shadow and queue report.
//
// Resolution tries the named environment variables in order and then falls
// back to `gh auth token`. Callers choose only which variables come first, so
// each keeps its documented precedence while sharing the fallback.
package ghtoken

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Environment variables the callers resolve from.
const (
	// GHTokenEnv is the variable gh itself reads first.
	GHTokenEnv = "GH_TOKEN"
	// GitHubTokenEnv is the variable GitHub Actions sets for a workflow.
	GitHubTokenEnv = "GITHUB_TOKEN"
	// GHAuthSource is the source Resolve reports for the gh fallback.
	GHAuthSource = "gh auth token"
)

// ErrNoToken reports that no variable was set and `gh auth token` returned
// nothing usable.
var ErrNoToken = errors.New("no GitHub token")

// ghAuthToken runs `gh auth token`. GITHUB_TOKEN is removed from the gh
// environment so gh reports its stored credentials, not a workflow token
// already considered (or deliberately skipped) by the caller. Tests replace it.
var ghAuthToken = func() (string, error) {
	cmd := exec.Command("gh", "auth", "token")
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, GitHubTokenEnv+"=") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	out, err := cmd.Output()
	return string(out), err
}

// Resolve returns the first non-blank value of envs, else the output of
// `gh auth token`. source names where the token came from (the variable name,
// or GHAuthSource) so callers can log it without logging the token. The
// error wraps ErrNoToken and says how to supply one.
func Resolve(envs ...string) (token, source string, err error) {
	for _, name := range envs {
		if t := strings.TrimSpace(os.Getenv(name)); t != "" {
			return t, name, nil
		}
	}
	out, gerr := ghAuthToken()
	if gerr != nil {
		return "", "", fmt.Errorf("%w: %s", ErrNoToken, hint(envs))
	}
	if t := strings.TrimSpace(out); t != "" {
		return t, GHAuthSource, nil
	}
	return "", "", fmt.Errorf("%w: `gh auth token` returned nothing; %s", ErrNoToken, hint(envs))
}

// hint says how to supply a token: "set GH_TOKEN or run `gh auth login`".
func hint(envs []string) string {
	if len(envs) == 0 {
		return "run `gh auth login`"
	}
	return "set " + strings.Join(envs, " or ") + " or run `gh auth login`"
}
