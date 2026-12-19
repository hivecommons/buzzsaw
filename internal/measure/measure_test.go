package measure

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/testutil"
)

func TestComputeFixture(t *testing.T) {
	fx := testutil.Fixture()
	rep, err := Compute(context.Background(), fx.Runs, fx)
	if err != nil {
		t.Fatal(err)
	}
	rep.Repo, rep.Backend = fx.Repo(), fx.Name()

	checks := []struct {
		name      string
		got, want float64
	}{
		{"heads", float64(rep.Heads), 5},
		{"runs", float64(rep.Runs), 8},
		{"jobs ran", float64(rep.Jobs), 19},
		{"total minutes", rep.TotalMinutes, 119},
		{"merged prs", float64(rep.Merged.Count), 3},
		{"heads per merged pr", rep.Merged.HeadsPerPRMean, 4.0 / 3},
		{"minutes per merged pr", rep.Merged.MinutesPerPR, (28.0 + 36 + 33) / 3},
		{"queue max", rep.QueueSeconds.Max, 60},
		{"cancelled share", rep.CancelledShare, 8.0 / 119},
	}
	for _, c := range checks {
		if math.Abs(c.got-c.want) > 0.02 {
			t.Errorf("%s: got %.3f want %.3f", c.name, c.got, c.want)
		}
	}
	var buf bytes.Buffer
	rep.WriteTable(&buf)
	testutil.Golden(t, "table.golden", buf.String())
	js, _ := json.MarshalIndent(rep, "", "  ")
	testutil.Golden(t, "report.golden.json", string(js))
}

func TestComputeEmpty(t *testing.T) {
	rep, err := Compute(context.Background(), nil, nil)
	if err != nil || rep.Heads != 0 || rep.MinutesPerHead != 0 {
		t.Fatalf("empty: %+v %v", rep, err)
	}
}

// estimatingAdapter adds ci.TimingEstimator to a FakeAdapter for tests.
type estimatingAdapter struct {
	*testutil.FakeAdapter
	estimated int
}

func (e *estimatingAdapter) EstimatedRuns() int { return e.estimated }

// TestComputeMinutesBasis covers the measure/diagnose reconciliation from
// https://github.com/hivecommons/buzzsaw/issues/134: minutes_per_head_mean
// can differ between separate fetches when the job-fetch budget runs out for
// a different share of runs each time. MinutesBasis exposes that share so
// the delta is explainable instead of looking like an error.
func TestComputeMinutesBasis(t *testing.T) {
	fx := testutil.Fixture()
	ad := &estimatingAdapter{FakeAdapter: fx, estimated: 2}
	rep, err := Compute(context.Background(), fx.Runs, ad)
	if err != nil {
		t.Fatal(err)
	}
	if rep.MinutesBasis == nil {
		t.Fatal("expected a minutes basis, got nil")
	}
	if rep.MinutesBasis.EstimatedRuns != 2 {
		t.Errorf("estimated runs = %d, want 2", rep.MinutesBasis.EstimatedRuns)
	}
	if rep.MinutesBasis.EstimatedShare <= 0 {
		t.Errorf("estimated share = %v, want > 0", rep.MinutesBasis.EstimatedShare)
	}

	plain, err := Compute(context.Background(), fx.Runs, fx)
	if err != nil {
		t.Fatal(err)
	}
	if plain.MinutesBasis != nil {
		t.Errorf("an adapter without TimingEstimator must leave MinutesBasis nil, got %+v", plain.MinutesBasis)
	}
}
