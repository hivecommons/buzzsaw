package obs

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq/fake"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
)

// The recorder must not hide the optional forge.FileLister, and must report
// unsupported (not an empty file list) when the wrapped forge lacks it.
func TestRecorderForwardsListFiles(t *testing.T) {
	f := fake.New("main", time.Now, time.Minute)
	f.AddPR(1, "main", map[string]string{"docs/a.md": "x"}, 0)
	tests := []struct {
		name    string
		forge   forge.Forge
		want    []string
		wantErr error
	}{
		{"wrapped forge lists files", f, []string{"docs/a.md"}, nil},
		// Embedding only the interface hides the fake's ListFiles.
		{"wrapped forge cannot list files", struct{ forge.Forge }{f}, nil, errors.ErrUnsupported},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var wrapped forge.Forge = NewRecorder(tc.forge, io.Discard, "v")
			fl, ok := wrapped.(forge.FileLister)
			if !ok {
				t.Fatal("recorder does not implement forge.FileLister")
			}
			got, err := fl.ListFiles(context.Background(), 1)
			if !errors.Is(err, tc.wantErr) || !slices.Equal(got, tc.want) {
				t.Fatalf("ListFiles = %v, %v; want %v, %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}
