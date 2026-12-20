package history

import (
	"testing"
	"time"
)

func TestRetentionFromEnv(t *testing.T) {
	cases := []struct {
		name string
		env  string
		want time.Duration
	}{
		{"unset", "", DefaultRetention},
		{"valid", "48h", 48 * time.Hour},
		{"exactly one bucket", "1h", time.Hour},
		{"below one bucket", "30m", DefaultRetention},
		{"negative", "-5h", DefaultRetention},
		{"unparseable", "soon", DefaultRetention},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(RetentionEnv, tc.env)
			if got := RetentionFromEnv(); got != tc.want {
				t.Fatalf("RetentionFromEnv() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMaxBucketsFromEnv(t *testing.T) {
	cases := []struct {
		name string
		env  string
		want int
	}{
		{"unset", "", DefaultMaxBuckets},
		{"valid", "100", 100},
		{"zero", "0", DefaultMaxBuckets},
		{"negative", "-3", DefaultMaxBuckets},
		{"unparseable", "many", DefaultMaxBuckets},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(MaxBucketsEnv, tc.env)
			if got := MaxBucketsFromEnv(); got != tc.want {
				t.Fatalf("MaxBucketsFromEnv() = %d, want %d", got, tc.want)
			}
		})
	}
}
