// Package config holds settings and file locations.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

type Duration struct{ time.Duration }

func (d *Duration) UnmarshalText(b []byte) (err error) {
	d.Duration, err = time.ParseDuration(string(b))
	if err == nil && d.Duration <= 0 {
		err = errors.New("must be more than 0")
	}
	return err
}

// othersSettings are the settings that only the CLI uses.
var othersSettings = []string{"signing.team"}

type Config struct {
	Master   string `toml:"master"`    // on a follower: the master's Tailscale name or IP
	Network  string `toml:"network"`   // auto, direct or socks5://host:port
	ImageDir string `toml:"image_dir"` // folder with another developer disk image than the downloaded one
	Timeouts struct {
		WDAIdle     Duration `toml:"wda_idle"`
		TunnelGrace Duration `toml:"tunnel_grace"`
		DaemonGrace Duration `toml:"daemon_grace"`
	} `toml:"timeouts"`
	Apps struct {
		Blocked []string `toml:"blocked"`
	} `toml:"apps"`
	Sync struct {
		Interval  Duration `toml:"interval"`
		AllowTags []string `toml:"allow_tags"` // computers that may sync, besides the user's own
	} `toml:"sync"`
	Signing struct {
		AnisetteURL string `toml:"anisette_url"` // server that makes this computer look like a Mac to Apple; "" for the usual one
	} `toml:"signing"`
}

type Paths struct {
	Config string // config.toml
	Data   string // devices/, pairing/, apple/, state/
}

// DefaultPaths returns the normal locations. AIRSWIPE_CONFIG and AIRSWIPE_DATA override them.
func DefaultPaths() (Paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, err
	}
	p := Paths{
		Config: filepath.Join(home, ".config", "airswipe", "config.toml"),
		Data:   filepath.Join(home, ".local", "share", "airswipe"),
	}
	if runtime.GOOS == "darwin" {
		p.Data = filepath.Join(home, "Library", "Application Support", "airswipe")
	}
	if v := os.Getenv("AIRSWIPE_CONFIG"); v != "" {
		p.Config = v
	}
	if v := os.Getenv("AIRSWIPE_DATA"); v != "" {
		p.Data = v
	}
	return p, nil
}

// Load reads the settings file, if there is one, and then the environment.
func Load(path string) (Config, error) {
	var c Config
	c.Network = "auto"
	c.Timeouts.WDAIdle.Duration = 10 * time.Minute
	c.Timeouts.TunnelGrace.Duration = 30 * time.Second
	c.Timeouts.DaemonGrace.Duration = 60 * time.Second
	c.Sync.Interval.Duration = 10 * time.Minute
	c.Sync.AllowTags = []string{"tag:ios-runner"}
	meta, err := toml.DecodeFile(path, &c)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return c, fmt.Errorf("settings: %w", err)
	}
	// A misspelled apps.blocked must not silently block nothing.
	for _, key := range meta.Undecoded() {
		if !slices.Contains(othersSettings, key.String()) {
			return c, fmt.Errorf("settings: unknown setting %s", key)
		}
	}
	for name, d := range map[string]*Duration{
		"AIRSWIPE_TIMEOUTS_WDA_IDLE":     &c.Timeouts.WDAIdle,
		"AIRSWIPE_TIMEOUTS_TUNNEL_GRACE": &c.Timeouts.TunnelGrace,
		"AIRSWIPE_TIMEOUTS_DAEMON_GRACE": &c.Timeouts.DaemonGrace,
		"AIRSWIPE_SYNC_INTERVAL":         &c.Sync.Interval,
	} {
		if v := os.Getenv(name); v != "" {
			if err := d.UnmarshalText([]byte(v)); err != nil {
				return c, fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	if v := os.Getenv("AIRSWIPE_NETWORK"); v != "" {
		c.Network = v
	}
	if v := os.Getenv("AIRSWIPE_MASTER"); v != "" {
		c.Master = v
	}
	if v := os.Getenv("AIRSWIPE_IMAGE_DIR"); v != "" {
		c.ImageDir = v
	}
	if v := os.Getenv("AIRSWIPE_SIGNING_ANISETTE_URL"); v != "" {
		c.Signing.AnisetteURL = v
	}
	for name, list := range map[string]*[]string{"AIRSWIPE_APPS_BLOCKED": &c.Apps.Blocked, "AIRSWIPE_SYNC_ALLOW_TAGS": &c.Sync.AllowTags} {
		if v, ok := os.LookupEnv(name); ok {
			*list = strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
		}
	}
	return c, nil
}
