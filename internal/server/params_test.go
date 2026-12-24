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

func TestNumericParams(t *testing.T) {
	parseInt := func(q url.Values) (float64, error) {
		n, err := intParam(q, "p")
		return float64(n), err
	}
	parseFloat := func(q url.Values) (float64, error) {
		return floatParam(q, "p")
	}
	cases := []struct {
		parse   func(url.Values) (float64, error)
		val     string
		want    float64
		wantErr bool
	}{
		{parseInt, "", 0, false},
		{parseInt, "0", 0, false},
		{parseInt, "42", 42, false},
		{parseInt, "-1", 0, true},
		{parseInt, "abc", 0, true},
		{parseInt, "1.5", 0, true},
		{parseFloat, "", 0, false},
		{parseFloat, "2.5", 2.5, false},
		{parseFloat, "0", 0, false},
		{parseFloat, "-0.1", 0, true},
		{parseFloat, "x", 0, true},
	}
	for _, c := range cases {
		q := url.Values{}
		if c.val != "" {
			q.Set("p", c.val)
		}
		got, err := c.parse(q)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("parse(%q) = %v, %v; want %v, wantErr %v", c.val, got, err, c.want, c.wantErr)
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
