// Package parts has the files that aircue needs besides its programs. They are inside this
// program, so an installation can't miss one, whichever installer put it there.
package parts

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/nicorobinreal/aircue/daemon/internal/fault"
	disk "github.com/nicorobinreal/aircue/daemon/internal/files"
)

//go:embed all:files
var files embed.FS

var (
	app    = part{files: files, name: "aircue.ipa", env: "AIRCUE_APP", mode: 0o600}
	helper = part{files: files, name: "aircue-apple", env: "AIRCUE_APPLE", mode: 0o700}
)

// App returns the path of the app as it is distributed.
func App() (string, error) { return app.path() }

// Helper returns the path of the program that talks to Apple.
func Helper() (string, error) { return helper.path() }

type part struct {
	files fs.FS
	name  string
	env   string // another file to use
	mode  os.FileMode
	mu    sync.Mutex
	raw   []byte
	hash  string
}

// path unpacks the file in the cache folder if it isn't there. Its name has a hash of the content,
// so versions don't mix.
func (p *part) path() (string, error) {
	if v := os.Getenv(p.env); v != "" {
		return v, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.raw == nil {
		raw, err := fs.ReadFile(p.files, "files/"+p.name)
		if err != nil {
			return "", fault.New(fault.NotConfigured, "this aircue was built without "+p.name, "install a release with install.sh, or build it with cli/build.sh")
		}
		sum := sha256.Sum256(raw)
		p.raw, p.hash = raw, hex.EncodeToString(sum[:8])
	}
	dir, err := cacheDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, p.hash+"-"+p.name)
	if info, err := os.Stat(path); err == nil && info.Mode().Perm() == p.mode && info.Size() == int64(len(p.raw)) {
		return path, nil
	}
	if err := write(path, p.raw, p.mode); err != nil {
		return "", fault.Wrap(fault.Internal, err, "can't unpack "+p.name, "check that the disk isn't full, and that you can write in "+dir)
	}
	// Those of other versions. One that still runs unpacks its own again.
	old, _ := filepath.Glob(filepath.Join(dir, "????????????????-"+p.name))
	for _, o := range old {
		if o != path {
			_ = os.Remove(o)
		}
	}
	return path, nil
}

// cacheDir uses the same rules as the CLI, in paths.ts.
func cacheDir() (string, error) {
	base := os.Getenv("AIRCUE_CACHE")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = disk.Folder(filepath.Join(home, ".cache"))
	}
	return filepath.Abs(filepath.Join(base, "parts"))
}

// write replaces path in one step, as two programs may do it at once.
func write(path string, raw []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = bytes.NewReader(raw).WriteTo(f)
	if err := errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
