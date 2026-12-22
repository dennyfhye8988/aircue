package registry

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
)

func TestUpgrade(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	var ran []int
	var broken error
	step := func(n int) func(string) error {
		return func(string) error { ran = append(ran, n); return broken }
	}
	steps := []func(string) error{step(1), step(2)}
	check := func(want ...int) {
		t.Helper()
		if !slices.Equal(ran, want) {
			t.Fatalf("ran %v, not %v", ran, want)
		}
		ran = nil
	}
	var all sync.WaitGroup
	for range 5 {
		all.Go(func() {
			if err := upgrade(dir, steps); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	check(1, 2)

	steps = append(steps, step(3), step(4))
	broken = errors.New("disk full")
	if upgrade(dir, steps) == nil {
		t.Error("no error")
	}
	check(3)
	broken = nil
	if err := upgrade(dir, steps); err != nil {
		t.Error(err)
	}
	check(3, 4)

	if err := upgrade(dir, steps[:2]); err == nil || fault.From(err).Code != fault.VersionMismatch {
		t.Error("newer data:", err)
	}
	_ = os.WriteFile(filepath.Join(dir, "schema"), []byte("x"), 0o600)
	if upgrade(dir, steps) == nil {
		t.Error("damaged: no error")
	}
	check()
}
