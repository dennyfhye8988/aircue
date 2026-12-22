package registry

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/files"
)

// upgrades change the data folder of older versions, in order. The file "schema" in the folder has
// the number of those that are done; versions up to 0.1.4 have no such file. Add new ones at the
// end, and never change or remove one. After a crash one can run twice, so that must be harmless.
var upgrades = []func(dir string) error{
	func(string) error { return nil }, // to 1: only the file itself
}

// Upgrade brings the data folder to this version, and refuses one of a newer version. Whatever
// uses the folder calls it first, so it doesn't matter how airswipe was updated.
func (r Registry) Upgrade() error { return upgrade(r.Dir, upgrades) }

func upgrade(dir string, steps []func(string) error) error {
	path := filepath.Join(dir, "schema")
	done, err := schema(path, len(steps))
	if err != nil || done == len(steps) {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	if done, err = schema(path, len(steps)); err != nil { // someone else may have done it meanwhile
		return err
	}
	for ; done < len(steps); done++ {
		if err := steps[done](dir); err != nil {
			return fault.Wrap(fault.Internal, err, "can't update the data in "+dir+" for this version", "correct the problem, then try again")
		}
		if err := files.Write(path, []byte(strconv.Itoa(done+1)+"\n")); err != nil {
			return err
		}
	}
	return nil
}

func schema(path string, known int) (int, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || n < 0 {
		return 0, fault.New(fault.Internal, path+" is damaged: it must have a number", "")
	}
	if n > known {
		return 0, fault.New(fault.VersionMismatch, fmt.Sprintf("a newer airswipe has used %s (its data has version %d, this airswipe knows %d)", filepath.Dir(path), n, known), "run `airswipe update`")
	}
	return n, nil
}
