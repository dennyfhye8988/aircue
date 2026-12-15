package phone

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/danielpaulus/go-ios/ios/afc"
)

const (
	lockPath  = "/.airswipe.lock"
	ownerPath = "/.airswipe.owner"

	// The phone needs about 30 s to free the lock of a computer that disappeared.
	lockRetryFor   = 45 * time.Second
	lockRetryEvery = time.Second
	pingEvery      = 5 * time.Second
	// Stop well before the phone gives the lock to someone else.
	lostAfter = 15 * time.Second
)

// Owner describes who holds the lock. It is only information; the lock itself decides.
type Owner struct {
	Host    string    `json:"host"`
	PID     int       `json:"pid"`
	Since   time.Time `json:"since"`
	Version string    `json:"version"`
}

// BusyError means another computer or process holds the lock.
type BusyError struct{ Owner *Owner }

func (e *BusyError) Error() string {
	if e.Owner == nil {
		return "the phone is in use"
	}
	return fmt.Sprintf("the phone is in use by %s since %s", e.Owner.Host, e.Owner.Since.Local().Format("15:04:05"))
}

// lockFS is the part of the phone's file service that the lock needs.
type lockFS interface {
	TryLock() error
	Unlock() error
	ReadOwner() (*Owner, error)
	WriteOwner(Owner) error
	RemoveOwner() error
	Ping() error
	Close() error
}

// Lock is an exclusive lock on the phone. The phone frees it if this computer disappears.
type Lock struct {
	mu   sync.Mutex // the file service handles one request at a time
	fs   lockFS
	lost chan struct{}
	done chan struct{}
	once sync.Once
}

// AcquireLock takes the lock. If it's taken, it waits only when the holder may be a
// leftover: one that started recently or ran on this computer. With wait, it waits until ctx ends.
func (s *Session) AcquireLock(ctx context.Context, version string, wait bool) (*Lock, error) {
	fs, err := openLockFS(s)
	if err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	me := Owner{Host: host, PID: os.Getpid(), Version: version}
	stop := context.AfterFunc(ctx, func() { _ = fs.Close() })
	defer stop()
	l, err := acquire(ctx, fs, me, wait, lockRetryFor, lockRetryEvery)
	if err != nil {
		_ = fs.Close()
		return nil, err
	}
	go l.watch(pingEvery, lostAfter)
	return l, nil
}

// LockHolder reports whether the lock is taken, and by whom if that is known. To find out, it
// takes a free lock for a moment.
func (s *Session) LockHolder(ctx context.Context) (taken bool, owner *Owner, err error) {
	_, err = within(ctx, func() (struct{}, error) {
		fs, err := openLockFS(s)
		if err != nil {
			return struct{}{}, err
		}
		defer fs.Close()
		err = fs.TryLock()
		if err == nil {
			return struct{}{}, fs.Unlock()
		}
		if errors.Is(err, afc.ErrWouldBlock) {
			taken = true
			owner, _ = fs.ReadOwner()
			err = nil
		}
		return struct{}{}, err
	})
	return taken, owner, err
}

func acquire(ctx context.Context, fs lockFS, me Owner, wait bool, retryFor, retryEvery time.Duration) (*Lock, error) {
	start := time.Now()
	for {
		err := fs.TryLock()
		if err == nil {
			break
		}
		if !errors.Is(err, afc.ErrWouldBlock) {
			return nil, fmt.Errorf("take the phone's lock: %w", err)
		}
		owner, _ := fs.ReadOwner() // missing or unreadable: report busy without details
		mayBeLeftover := owner == nil || owner.Host == me.Host || time.Since(owner.Since) < retryFor
		if !wait && (!mayBeLeftover || time.Since(start) >= retryFor) {
			return nil, &BusyError{Owner: owner}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(retryEvery):
		}
	}
	me.Since = time.Now().UTC()
	if err := fs.WriteOwner(me); err != nil {
		return nil, fmt.Errorf("write the lock owner: %w", err)
	}
	return &Lock{fs: fs, lost: make(chan struct{}), done: make(chan struct{})}, nil
}

// Lost is closed when the phone stopped answering. Stop using the phone at once: it will
// soon give the lock to someone else.
func (l *Lock) Lost() <-chan struct{} { return l.lost }

func (l *Lock) watch(every, limit time.Duration) {
	for {
		select {
		case <-l.done:
			return
		case <-time.After(every):
		}
		answer := make(chan error, 1)
		go func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			answer <- l.fs.Ping()
		}()
		select {
		case <-l.done:
			return
		case err := <-answer:
			if err == nil {
				continue
			}
		case <-time.After(limit - every):
		}
		select {
		case <-l.done: // released meanwhile, so the failed ping means nothing
		default:
			close(l.lost)
			_ = l.fs.Close()
		}
		return
	}
}

// Release gives the phone back. Closing the connection frees the lock even if the rest fails.
func (l *Lock) Release() error {
	var err error
	l.once.Do(func() {
		close(l.done)
		select {
		case <-l.lost:
			return // already closed
		default:
		}
		released := make(chan error, 1)
		go func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			released <- errors.Join(l.fs.RemoveOwner(), l.fs.Unlock())
		}()
		select {
		case err = <-released:
		case <-time.After(3 * time.Second):
			err = errors.New("the phone did not confirm the release; it frees the lock in about 30 s")
		}
		err = errors.Join(err, l.fs.Close())
	})
	return err
}

// afcLockFS implements lockFS with the phone's AFC service.
type afcLockFS struct {
	client *afc.Client
	file   *afc.File
}

func openLockFS(s *Session) (*afcLockFS, error) {
	client, err := afc.New(s.Device)
	if err != nil {
		return nil, fmt.Errorf("open the phone's file service: %w", err)
	}
	file, err := client.Open(lockPath, afc.READ_WRITE_CREATE)
	if err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("open the lock file: %w", err)
	}
	return &afcLockFS{client: client, file: file}, nil
}

func (a *afcLockFS) TryLock() error     { return a.file.TryLock() }
func (a *afcLockFS) Unlock() error      { return a.file.Unlock() }
func (a *afcLockFS) RemoveOwner() error { return a.client.Remove(ownerPath) }
func (a *afcLockFS) Close() error       { return a.client.Close() }

func (a *afcLockFS) Ping() error {
	_, err := a.client.DeviceInfo()
	return err
}

func (a *afcLockFS) ReadOwner() (*Owner, error) {
	f, err := a.client.Open(ownerPath, afc.READ_ONLY)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return nil, err
	}
	var o Owner
	if err := json.Unmarshal(raw, &o); err != nil {
		return nil, err
	}
	return &o, nil
}

func (a *afcLockFS) WriteOwner(o Owner) error {
	raw, err := json.Marshal(o)
	if err != nil {
		return err
	}
	f, err := a.client.Open(ownerPath, afc.WRITE_ONLY_CREATE_TRUNC)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	return errors.Join(err, f.Close())
}
