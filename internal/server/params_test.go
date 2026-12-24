package server

import (
	"net/url"
	"testing"
)

func TestValidateRepo(t *testing.T) {
	cases := []struct {
		repo    string
		wantErr bool
	}{
		{"hivecommons/buzzsaw", false},
		{"", true},
		{"noslash", true},
		{"a/b/c", true},
		{"owner/..", true},
		{"../repo", true},
		{"owner/.", true},
		{"owner/repo name", true},
	}
	for _, c := range cases {
		err := validateRepo(c.repo)
		if (err != nil) != c.wantErr {
			t.Errorf("validateRepo(%q) err = %v, wantErr %v", c.repo, err, c.wantErr)
		}
	}
}

func TestIntParam(t *testing.T) {
	cases := []struct {
		val     string
		want    int
		wantErr bool
	}{
		{"", 0, false},
		{"0", 0, false},
		{"42", 42, false},
		{"-1", 0, true},
		{"abc", 0, true},
		{"1.5", 0, true},
	}
	for _, c := range cases {
		q := url.Values{}
		if c.val != "" {
			q.Set("n", c.val)
		}
		got, err := intParam(q, "n")
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("intParam(%q) = %d, %v; want %d, wantErr %v", c.val, got, err, c.want, c.wantErr)
		}
	}
}

func TestFloatParam(t *testing.T) {
	cases := []struct {
		val     string
		want    float64
		wantErr bool
	}{
		{"", 0, false},
		{"2.5", 2.5, false},
		{"0", 0, false},
		{"-0.1", 0, true},
		{"x", 0, true},
	}
	for _, c := range cases {
		q := url.Values{}
		if c.val != "" {
			q.Set("f", c.val)
		}
		got, err := floatParam(q, "f")
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("floatParam(%q) = %v, %v; want %v, wantErr %v", c.val, got, err, c.want, c.wantErr)
		}
	}
}

func TestCacheParams(t *testing.T) {
	q := url.Values{"cache_cap_gb": {"10"}, "cache_overage_usd": {"0.5"}}
	capGB, usd, err := cacheParams(q)
	if err != nil || capGB != 10 || usd != 0.5 {
		t.Fatalf("cacheParams = %v, %v, %v", capGB, usd, err)
	}
	for _, bad := range []url.Values{{"cache_cap_gb": {"-1"}}, {"cache_overage_usd": {"nope"}}} {
		if _, _, err := cacheParams(bad); err == nil {
			t.Errorf("cacheParams(%v) want error", bad)
		}
	}
}
