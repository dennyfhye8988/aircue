package phone

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/danielpaulus/go-ios/ios/afc"
)

type fakeFS struct {
	refusals int // how many times TryLock is refused; -1 means always
	lockErr  error
	owner    *Owner
	ping     func() error
	tries    int
	unlocked bool
	closed   bool
}

func (f *fakeFS) TryLock() error {
	f.tries++
	if f.lockErr != nil {
		return f.lockErr
	}
	if f.refusals < 0 || f.tries <= f.refusals {
		return afc.ErrWouldBlock
	}
	return nil
}
func (f *fakeFS) Unlock() error { f.unlocked = true; return nil }
func (f *fakeFS) ReadOwner() (*Owner, error) {
	if f.owner == nil {
		return nil, errors.New("missing")
	}
	return f.owner, nil
}
func (f *fakeFS) WriteOwner(o Owner) error { f.owner = &o; return nil }
func (f *fakeFS) RemoveOwner() error       { f.owner = nil; return nil }
func (f *fakeFS) Ping() error              { return f.ping() }
func (f *fakeFS) Close() error             { f.closed = true; return nil }

var me = Owner{Host: "me", PID: 1}

func take(fs *fakeFS) (*Lock, error) {
	return acquire(context.Background(), fs, me, false, 50*time.Millisecond, time.Millisecond)
}

func TestAcquireFreeLockAndRelease(t *testing.T) {
	fs := &fakeFS{}
	l, err := take(fs)
	if err != nil {
		t.Fatal(err)
	}
	if fs.owner == nil || fs.owner.Host != "me" || fs.owner.Since.IsZero() {
		t.Fatalf("owner not written: %+v", fs.owner)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if !fs.unlocked || !fs.closed || fs.owner != nil {
		t.Fatalf("not released: %+v", fs)
	}
	if err := l.Release(); err != nil { // a second call does nothing
		t.Fatal(err)
	}
}

func TestBusyAtOnceWhenAnotherComputerIsEstablished(t *testing.T) {
	fs := &fakeFS{refusals: -1, owner: &Owner{Host: "other", Since: time.Now().Add(-time.Hour)}}
	_, err := take(fs)
	var busy *BusyError
	if !errors.As(err, &busy) || busy.Owner.Host != "other" {
		t.Fatalf("got %v", err)
	}
	if fs.tries != 1 {
		t.Fatalf("retried %d times", fs.tries)
	}
}

func TestWaitsForLeftoverLock(t *testing.T) {
	for name, owner := range map[string]*Owner{
		"this computer": {Host: "me", Since: time.Now().Add(-time.Hour)},
		"recent":        {Host: "other", Since: time.Now()},
		"unknown":       nil,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := take(&fakeFS{refusals: 3, owner: owner}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestGivesUpAfterRetries(t *testing.T) {
	_, err := take(&fakeFS{refusals: -1})
	var busy *BusyError
	if !errors.As(err, &busy) {
		t.Fatalf("got %v", err)
	}
}

func TestOtherLockErrorIsNotBusy(t *testing.T) {
	_, err := take(&fakeFS{lockErr: errors.New("boom")})
	var busy *BusyError
	if err == nil || errors.As(err, &busy) {
		t.Fatalf("got %v", err)
	}
}

func TestLostWhenPhoneStopsAnswering(t *testing.T) {
	hang := make(chan struct{})
	defer close(hang)
	for name, ping := range map[string]func() error{
		"error": func() error { return errors.New("gone") },
		"hangs": func() error { <-hang; return nil },
	} {
		t.Run(name, func(t *testing.T) {
			l, err := take(&fakeFS{ping: ping})
			if err != nil {
				t.Fatal(err)
			}
			go l.watch(time.Millisecond, 20*time.Millisecond)
			select {
			case <-l.Lost():
			case <-time.After(2 * time.Second):
				t.Fatal("loss not noticed")
			}
		})
	}
}

func TestLoadRecord(t *testing.T) {
	dir := t.TempDir()
	good := `{"host_identifier":"H","host_private_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","udid":"U"}`
	for name, c := range map[string]struct {
		body string
		mode os.FileMode
		ok   bool
	}{
		"good":       {good, 0o600, true},
		"open perms": {good, 0o644, false},
		"incomplete": {`{"udid":"U"}`, 0o600, false},
		"not json":   {"x", 0o600, false},
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(dir, name)
			if err := os.WriteFile(p, []byte(c.body), c.mode); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadRecord(p); (err == nil) != c.ok {
				t.Fatalf("got %v", err)
			}
		})
	}
}
