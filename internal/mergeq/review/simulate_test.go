package review

import (
	"fmt"
	"strings"
	"testing"
)

func TestSimulateSensitivity(t *testing.T) {
	const demand = 28.5
	starved := Simulate(PolicyReadiness, demand, 10)
	ample := Simulate(PolicyReadiness, demand, 60)
	if starved.MergesPerHr >= ample.MergesPerHr || ample.MergesPerHr < demand*0.9 {
		t.Fatalf("merges must rise with review throughput: %+v vs %+v", starved, ample)
	}
	if Simulate(PolicyReadiness, demand, 30).Backlog > Simulate(PolicyFIFO, demand, 30).Backlog {
		t.Fatal("readiness policy must not build a larger backlog than fifo")
	}
	if Simulate(PolicyFIFO, 86, 30) != Simulate(PolicyFIFO, 86, 30) {
		t.Fatal("simulation must be deterministic")
	}
	var b strings.Builder
	WriteSimTable(&b, []float64{28.5}, []float64{30})
	if !strings.Contains(b.String(), "SIMULATED") {
		t.Fatal("table must be labelled SIMULATED")
	}
}

func TestSimulateTable(t *testing.T) {
	demands := []float64{28.5, 86}
	rates := []float64{15, 30, 60}
	var b strings.Builder
	WriteSimTable(&b, demands, rates)
	out := b.String()
	if testing.Verbose() {
		t.Log("\n" + out)
	}
	if got, want := strings.Count(out, "SIMULATED, demand "), len(demands); got != want {
		t.Fatalf("demand sections = %d, want %d\n%s", got, want, out)
	}
	for _, want := range []string{"demand 28.5 PRs/hr", "demand 86.0 PRs/hr", "| reviews/hr | policy |", "|---:|---|"} {
		if !strings.Contains(out, want) {
			t.Fatalf("table missing %q\n%s", want, out)
		}
	}
	// One row per rate and policy, in every demand section.
	for _, p := range []Policy{PolicyFIFO, PolicyReadiness} {
		for _, r := range rates {
			row := fmt.Sprintf("| %.0f | %s | ", r, p)
			if got := strings.Count(out, row); got != len(demands) {
				t.Fatalf("rows starting %q = %d, want %d\n%s", row, got, len(demands), out)
			}
		}
	}
	// A rendered row must carry the simulator's own numbers.
	s := Simulate(PolicyFIFO, 28.5, 30)
	want := fmt.Sprintf("| 30 | %s | %.1f | %.1f | %.1f | %d |\n", PolicyFIFO, s.MergesPerHr, s.ReviewWaitP90, s.LeadMinP50, s.Backlog)
	if !strings.Contains(out, want) {
		t.Fatalf("table missing row %q\n%s", want, out)
	}
}
