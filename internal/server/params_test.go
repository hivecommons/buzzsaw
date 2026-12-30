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

func TestValidateBase(t *testing.T) {
	cases := []struct {
		base    string
		wantErr bool
	}{
		{"main", false},
		{"fix/520-validate-unstick-base", false},
		{"release/v1.2", false},
		{"", true},
		{"..", true},
		{"../main", true},
		{"main/..", true},
		{"/main", true},
		{"main/", true},
		{"main//x", true},
		{"main?state=open", true},
		{"main#frag", true},
		{"ma in", true},
		{"main%2f", true},
	}
	for _, c := range cases {
		err := validateBase(c.base)
		if (err != nil) != c.wantErr {
			t.Errorf("validateBase(%q) err = %v, wantErr %v", c.base, err, c.wantErr)
		}
	}
}

func TestUnstickQueryBase(t *testing.T) {
	ok := url.Values{"repo": {"o/r"}, "base": {"fix/520-x"}}
	if uq, err := unstickQuery(ok); err != nil || uq.Base != "fix/520-x" {
		t.Errorf("unstickQuery(%v) = %v, %v; want base kept", ok, uq.Base, err)
	}
	if uq, err := unstickQuery(url.Values{"repo": {"o/r"}}); err != nil || uq.Base != "main" {
		t.Errorf("unstickQuery without base = %v, %v; want main default", uq.Base, err)
	}
	for _, base := range []string{"../x", "main?x", "a//b", "a/../b"} {
		q := url.Values{"repo": {"o/r"}, "base": {base}}
		if _, err := unstickQuery(q); err == nil {
			t.Errorf("unstickQuery(base=%q) want error", base)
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
