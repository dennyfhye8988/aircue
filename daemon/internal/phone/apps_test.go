package phone

import (
	"errors"
	"slices"
	"testing"
)

func TestAppWatch(t *testing.T) {
	ids := map[string]string{"/var/A.app": "a", "/var/B.app": "b"}
	newer := map[string]string{"/var/A.app": "a", "/var/C.app": "c"}
	w := newAppWatch(ids, func() (map[string]string, error) { return newer, nil }, func() error { return nil })
	check := func(want ...string) {
		t.Helper()
		got, err := w.Running()
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("got %v, %v; want %v", got, err, want)
		}
	}
	check()
	w.note(appPath("/private/var/A.app/"), "Running")
	check("a")
	w.note("/var/B.app", "Running")
	w.note("/var/A.app", "Suspended")
	check("b")
	w.note("/var/B.app", "Terminated")
	w.note("/var/C.app", "Running") // installed later
	check("c")
	w.note("/var/D.app", "Running")
	if _, err := w.Running(); err == nil {
		t.Fatal("accepted an unknown app")
	}
	w.note("/var/D.app", "Suspended")
	w.follow(func() (map[string]any, error) { return nil, errors.New("gone") })
	if _, err := w.Running(); err == nil {
		t.Fatal("still answers after iOS stopped reporting")
	}
}
