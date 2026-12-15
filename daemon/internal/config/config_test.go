package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if c, err := Load(path); err != nil || c.Network != "auto" || c.Timeouts.WDAIdle.Duration != 10*time.Minute {
		t.Fatalf("defaults: %+v, %v", c, err)
	}
	write := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("role = \"master\"\n[timeouts]\nwda_idle = \"2m\"\n[apps]\nblocked = [\"a\"]\n[sync]\ninterval = \"1m\"\n")
	t.Setenv("AIRSWIPE_TIMEOUTS_TUNNEL_GRACE", "5s")
	c, err := Load(path)
	if err != nil || c.Timeouts.WDAIdle.Duration != 2*time.Minute || c.Timeouts.TunnelGrace.Duration != 5*time.Second || !slices.Equal(c.Apps.Blocked, []string{"a"}) {
		t.Fatalf("%+v, %v", c, err)
	}
	for _, bad := range []string{"[apps]\nblock = [\"a\"]\n", "[app]\nblocked = [\"a\"]\n", "[timeouts]\nwda_idle = \"0s\"\n"} {
		write(bad)
		if _, err := Load(path); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
