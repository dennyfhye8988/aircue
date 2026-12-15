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
var othersSettings = []string{"role", "master", "signing", "sync"}

type Config struct {
	Network  string `toml:"network"`   // auto, direct or socks5://host:port
	ImageDir string `toml:"image_dir"` // folder with the developer disk image; default Xcode's own
	Timeouts struct {
		WDAIdle     Duration `toml:"wda_idle"`
		TunnelGrace Duration `toml:"tunnel_grace"`
		DaemonGrace Duration `toml:"daemon_grace"`
	} `toml:"timeouts"`
	Apps struct {
		Blocked []string `toml:"blocked"`
	} `toml:"apps"`
}

type Paths struct {
	Config string // config.toml
	Data   string // devices/, pairing/, wda/, state/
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
	c.ImageDir = "/Library/Developer/DeveloperDiskImages/iOS_DDI/Restore"
	c.Timeouts.WDAIdle.Duration = 10 * time.Minute
	c.Timeouts.TunnelGrace.Duration = 30 * time.Second
	c.Timeouts.DaemonGrace.Duration = 60 * time.Second
	meta, err := toml.DecodeFile(path, &c)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return c, fmt.Errorf("settings: %w", err)
	}
	// A misspelled apps.blocked must not silently block nothing.
	for _, key := range meta.Undecoded() {
		if !slices.Contains(othersSettings, key[0]) {
			return c, fmt.Errorf("settings: unknown setting %s", key)
		}
	}
	for name, d := range map[string]*Duration{
		"AIRSWIPE_TIMEOUTS_WDA_IDLE":     &c.Timeouts.WDAIdle,
		"AIRSWIPE_TIMEOUTS_TUNNEL_GRACE": &c.Timeouts.TunnelGrace,
		"AIRSWIPE_TIMEOUTS_DAEMON_GRACE": &c.Timeouts.DaemonGrace,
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
	if v := os.Getenv("AIRSWIPE_IMAGE_DIR"); v != "" {
		c.ImageDir = v
	}
	if v, ok := os.LookupEnv("AIRSWIPE_APPS_BLOCKED"); ok {
		c.Apps.Blocked = strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
	}
	return c, nil
}
