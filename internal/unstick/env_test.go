package unstick

import (
	"testing"
	"time"
)

func TestEnvIntFallsBackUnlessPositiveInteger(t *testing.T) {
	const name = "BUZZSAW_TEST_ENV_INT"
	cases := []struct {
		name string
		val  string
		want int
	}{
		{"unset", "", 7},
		{"positive", "12", 12},
		{"zero", "0", 7},
		{"negative", "-3", 7},
		{"garbage", "many", 7},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv(name, c.val)
			if got := EnvInt(name, 7); got != c.want {
				t.Fatalf("EnvInt(%q) = %d, want %d", c.val, got, c.want)
			}
		})
	}
}

func TestEnvDurFallsBackUnlessPositiveDuration(t *testing.T) {
	const name = "BUZZSAW_TEST_ENV_DUR"
	def := 3 * time.Minute
	cases := []struct {
		name string
		val  string
		want time.Duration
	}{
		{"unset", "", def},
		{"positive", "45s", 45 * time.Second},
		{"zero", "0s", def},
		{"negative", "-1m", def},
		{"garbage", "soon", def},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv(name, c.val)
			if got := EnvDur(name, def); got != c.want {
				t.Fatalf("EnvDur(%q) = %v, want %v", c.val, got, c.want)
			}
		})
	}
}

func TestResolveIntervalPrefersArgumentThenEnvThenDefault(t *testing.T) {
	t.Setenv(IntervalEnv, "")
	if got := ResolveInterval(time.Minute); got != time.Minute {
		t.Fatalf("explicit interval = %v, want 1m", got)
	}
	if got := ResolveInterval(0); got != DefaultInterval() {
		t.Fatalf("no interval and no env = %v, want default %v", got, DefaultInterval())
	}
	t.Setenv(IntervalEnv, "30s")
	if got := ResolveInterval(0); got != 30*time.Second {
		t.Fatalf("env interval = %v, want 30s", got)
	}
	if got := ResolveInterval(2 * time.Minute); got != 2*time.Minute {
		t.Fatalf("explicit interval must beat env, got %v", got)
	}
	t.Setenv(IntervalEnv, "bogus")
	if got := ResolveInterval(-time.Second); got != DefaultInterval() {
		t.Fatalf("invalid env and negative argument = %v, want default %v", got, DefaultInterval())
	}
}

func TestTTLReadsEnvOrDefault(t *testing.T) {
	t.Setenv(TTLEnv, "")
	if got := TTL(); got != defaultTTL {
		t.Fatalf("TTL() = %v, want %v", got, defaultTTL)
	}
	t.Setenv(TTLEnv, "10s")
	if got := TTL(); got != 10*time.Second {
		t.Fatalf("TTL() = %v, want 10s", got)
	}
}
