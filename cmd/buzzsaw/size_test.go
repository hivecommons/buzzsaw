package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"strings"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/size"
)

func parseSize(t *testing.T, args ...string) (size.Params, string, error) {
	t.Helper()
	fs := flag.NewFlagSet("size", flag.ContinueOnError)
	tier, apply := sizeFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse %v: %v", args, err)
	}
	return buildSizeParams(*tier, fs, apply)
}

func TestBuildSizeParams(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantTier   string
		wantMerges float64
		check      func(*testing.T, size.Params)
	}{
		{name: "no flags uses the default merge rate tier", wantTier: size.Tier250k, wantMerges: 250_000},
		{name: "explicit tier keeps its preset merge rate", args: []string{"-tier", "1m"}, wantTier: size.Tier1M, wantMerges: 1_000_000},
		{name: "merge rate picks the nearest tier", args: []string{"-merges-per-year", "3000000"}, wantTier: size.Tier5M, wantMerges: 3_000_000},
		{name: "mid merge rate picks the middle tier", args: []string{"-merges-per-year", "1000000"}, wantTier: size.Tier1M, wantMerges: 1_000_000},
		{
			name: "explicit tier wins over merge rate for the preset but the rate still applies",
			args: []string{"-tier", "5m", "-merges-per-year", "10"}, wantTier: size.Tier5M, wantMerges: 10,
		},
		{
			name:     "only flags that were set override the preset",
			args:     []string{"-tier", "1m", "-batch", "9", "-runners-per-node", "4", "-job-cap", "60", "-self-hosted-capacity", "7", "-observed-peak-jobs", "33"},
			wantTier: size.Tier1M, wantMerges: 1_000_000,
			check: func(t *testing.T, p size.Params) {
				want, _ := size.Preset(size.Tier1M)
				got := []float64{p.Batch, float64(p.RunnersPerNode), float64(p.JobCap), float64(p.SelfHostedCapacity), float64(p.ObservedPeakJobs)}
				for i, w := range []float64{9, 4, 60, 7, 33} {
					if got[i] != w {
						t.Errorf("override %d not applied: got %v want %v (%+v)", i, got[i], w, p)
					}
				}
				if p.PassRate != want.PassRate || p.H1 != want.H1 || p.Queue != want.Queue {
					t.Errorf("unset flags clobbered the preset: got %+v want %+v", p, want)
				}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, tier, err := parseSize(t, tc.args...)
			if err != nil {
				t.Fatal(err)
			}
			if tier != tc.wantTier {
				t.Errorf("tier = %q, want %q", tier, tc.wantTier)
			}
			if p.MergesPerYear != tc.wantMerges {
				t.Errorf("MergesPerYear = %v, want %v", p.MergesPerYear, tc.wantMerges)
			}
			if tc.check != nil {
				tc.check(t, p)
			}
		})
	}
}

func TestBuildSizeParamsUnknownTier(t *testing.T) {
	if _, _, err := parseSize(t, "-tier", "2m"); err == nil || !strings.Contains(err.Error(), "unknown tier") {
		t.Fatalf("err = %v, want unknown tier", err)
	}
}

func TestRunSize(t *testing.T) {
	t.Run("table output", func(t *testing.T) {
		var out, errb bytes.Buffer
		if code := runSize([]string{"-tier", "250k"}, &out, &errb); code != 0 {
			t.Fatalf("exit %d, stderr %q", code, errb.String())
		}
		if out.Len() == 0 {
			t.Error("empty table output")
		}
	})
	t.Run("json output carries the resolved tier", func(t *testing.T) {
		var out, errb bytes.Buffer
		if code := runSize([]string{"-json", "-merges-per-year", "3000000"}, &out, &errb); code != 0 {
			t.Fatalf("exit %d, stderr %q", code, errb.String())
		}
		var got map[string]any
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		if got["tier"] != size.Tier5M {
			t.Errorf("tier = %v, want %s", got["tier"], size.Tier5M)
		}
	})
	t.Run("bad flag exits 2", func(t *testing.T) {
		var out, errb bytes.Buffer
		if code := runSize([]string{"-nope"}, &out, &errb); code != 2 {
			t.Errorf("exit %d, want 2", code)
		}
	})
	t.Run("unknown tier exits 2 with a message", func(t *testing.T) {
		var out, errb bytes.Buffer
		if code := runSize([]string{"-tier", "bogus"}, &out, &errb); code != 2 {
			t.Errorf("exit %d, want 2", code)
		}
		if !strings.Contains(errb.String(), "size: unknown tier") {
			t.Errorf("stderr = %q", errb.String())
		}
	})
	t.Run("invalid params exit 2", func(t *testing.T) {
		var out, errb bytes.Buffer
		if code := runSize([]string{"-tier", "250k", "-pass-rate", "-1"}, &out, &errb); code != 2 {
			t.Errorf("exit %d, want 2; stdout %q", code, out.String())
		}
	})
}
