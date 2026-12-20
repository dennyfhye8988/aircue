package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/nicorobinreal/airswipe/daemon/internal/files"
)

// imageURL is a public copy of Apple's developer disk image 27.2 (27B52), as a cryptex. The
// checksums below pin its content, and Apple signs it for each phone. The companion app
// carries the same files; see companion/build.sh.
const imageURL = "https://raw.githubusercontent.com/doronz88/DeveloperDiskImage/a9ae4c1c47105d195d860badf04c0e2a835b99d8/PersonalizedImages/Xcode_iOS_DDI_Cryptex"

var imageFiles = map[string]string{
	"BuildManifest.plist":    "537391eb2f37e604fc693f422c1568af97220067853e663391ba3e8258569d6e",
	"Image.dmg":              "500d4139f7963650e6c796d950267ed38909e7d183ad26bba073257529bfe173",
	"Image.dmg.trustcache":   "2719aa3f1c99245432512116fb8a56d55ec224c706e545772d4c17c1233ac475",
	"Image.dmg.cryptex_info": "0180ee20ce5daa7978fe38f24c742361726789ea6af82c3c1d2afc480734a531",
	"Image.dmg.root_hash":    "5f3281961396be5fe008e11641ffc25c7db24c11d3789ff0c4ff0fa6d47b94ca",
}

// ImageDir is the folder with Apple's developer disk image: the configured one, if any.
func (r Registry) ImageDir(configured string) string {
	if configured != "" {
		return configured
	}
	return filepath.Join(r.Dir, "image")
}

// FetchImage returns the folder with the disk image. Unless a folder is configured, it first
// downloads the files that are missing or different.
func (r Registry) FetchImage(ctx context.Context, configured string) (string, error) {
	dir := r.ImageDir(configured)
	if configured != "" {
		return dir, nil
	}
	return dir, fetch(ctx, imageURL, imageFiles, dir)
}

func fetch(ctx context.Context, url string, sums map[string]string, dir string) error {
	for name, sum := range sums {
		path := filepath.Join(dir, name)
		if raw, err := os.ReadFile(path); err == nil && checksum(raw) == sum {
			continue
		}
		raw, err := download(ctx, url+"/"+name)
		if err != nil {
			return fmt.Errorf("download the disk image: %w", err)
		}
		if checksum(raw) != sum {
			return fmt.Errorf("download the disk image: %s isn't the expected file", name)
		}
		if err := files.Write(path, raw); err != nil {
			return err
		}
	}
	return nil
}

func checksum(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 100<<20))
}
