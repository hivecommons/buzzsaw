package recommend

import (
	"bytes"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/testutil"
)

func TestVerificationWriteTableGolden(t *testing.T) {
	tests := []struct {
		golden string
		v      Verification
	}{
		{"verify_pass.golden", Verification{ID: "bz-0123456789ab", HeadsMeasured: 22, BaselineHeads: 24, BaselinePerHead: 10, AfterPerHead: 7, MeasuredSaving: 3, MeetsAcceptance: true}},
		{"verify_fail_explicit_baseline.golden", Verification{ID: "bz-0123456789ab", HeadsMeasured: 22, BaselinePerHead: 10, AfterPerHead: 9.5, MeasuredSaving: 0.5}},
		{"verify_thin_after.golden", Verification{ID: "bz-0123456789ab", HeadsMeasured: 5, BaselineHeads: 30, BaselinePerHead: 10, AfterPerHead: 6, MeasuredSaving: 4, InsufficientData: true}},
		{"verify_thin_baseline.golden", Verification{ID: "bz-0123456789ab", HeadsMeasured: 25, BaselineHeads: 4, BaselinePerHead: 0, AfterPerHead: 6, MeasuredSaving: -6, InsufficientData: true}},
		{"verify_notes.golden", Verification{ID: "bz-0123456789ab", HeadsMeasured: 25, BaselineHeads: 25, BaselinePerHead: 9, AfterPerHead: 6, MeasuredSaving: 3, MeetsAcceptance: true, Notes: []string{"issue lookup failed: rate limited", "the after window falls back to the default window, not the window since the merge"}}},
	}
	for _, tc := range tests {
		t.Run(tc.golden, func(t *testing.T) {
			var buf bytes.Buffer
			tc.v.WriteTable(&buf, "o/r", MinVerifyHeads)
			testutil.Golden(t, tc.golden, buf.String())
		})
	}
}
