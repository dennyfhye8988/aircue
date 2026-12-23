package device

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nicorobinreal/airswipe/daemon/internal/config"
	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

// fakePhone is a phone, its lock and its WDA.
type fakePhone struct {
	overlay    bool // iOS keeps old touch listeners
	launched   []string
	mu         sync.Mutex
	locked     bool
	front      string
	frontErr   bool
	running    []string // what iOS reports; nil means the app in front
	runningErr error
	calls      []string // what reached WDA
	connects   int
	closes     int
	held       bool
	conflicts  int // a start while we still held the lock
	releases   int
	stops      int
	startErr   error
	hang       bool // WDA doesn't start
	known      bool // WDA was installed last time
	missing    bool // WDA isn't installed
	watches    int
	checks     int
	devModeOff bool
	pin        int // of the installed app
	installed  []string
	lost       chan struct{}
	wdaDone    chan struct{}
	wda        *httptest.Server
}

func newFake(t *testing.T) *fakePhone {
	f := &fakePhone{front: "com.owner.app"}
	f.wda = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.calls = append(f.calls, r.Method+" "+r.URL.Path)
		f.mu.Unlock()
		if r.URL.Path == "/slow" || r.URL.Path == "/" { // "/" is the video stream
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		fmt.Fprintf(w, `{"value":%q}`, body)
	}))
	t.Cleanup(func() { f.wda.CloseClientConnections(); f.wda.Close() })
	return f
}

func (f *fakePhone) set(fn func()) { f.mu.Lock(); defer f.mu.Unlock(); fn() }
func (f *fakePhone) seen() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, ",")
}

func (f *fakePhone) connect(_ context.Context, _ registry.Device, _ stepFunc) (link, error) {
	f.set(func() { f.connects++ })
	return fakeLink{f}, nil
}
func (f *fakePhone) Locked(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.locked, nil
}
func (f *fakePhone) AcquireLock(context.Context, bool) (lease, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.held { // like the real one, which would retry for 45 s
		f.conflicts++
		return nil, errors.New("held")
	}
	f.held = true
	f.lost = make(chan struct{})
	return fakeLease{f, f.lost}, nil
}
func (f *fakePhone) PrepareImage(context.Context) (string, bool, error) {
	if f.devModeOff {
		return "", false, developerModeError()
	}
	return "", true, nil
}
func (f *fakePhone) KnownWDA() (int, bool) { return 1, f.known }
func (f *fakePhone) PrepareWDA(context.Context) (string, bool, error) {
	f.checks++
	was := f.missing
	f.missing = false
	return "", !was, nil
}
func (f *fakePhone) WatchApps(context.Context) (appWatch, error) { f.watches++; return f, nil }
func (f *fakePhone) Running() ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.running != nil {
		return f.running, f.runningErr
	}
	return []string{f.front, "wda"}, f.runningErr
}
func (f *fakePhone) StartWDA(ctx context.Context, _ func()) (driver, error) {
	if f.hang {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if f.missing {
		return nil, errors.New("not installed")
	}
	if f.startErr != nil {
		return nil, f.startErr
	}
	f.set(func() { f.wdaDone = make(chan struct{}) })
	return fakeDriver{f, f.wdaDone}, nil
}
func (f *fakePhone) Inspect(context.Context) Inspection {
	return Inspection{ImageMounted: true, DevModeOff: f.devModeOff, Pin: 1, Ours: 1, LockTaken: f.held}
}
func (f *fakePhone) Dial(ctx context.Context, _ int) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", f.wda.Listener.Addr().String())
}
func (f *fakePhone) Close() {}
func (f *fakePhone) EndOverlay(context.Context) (bool, error) {
	had := f.overlay
	f.overlay = false
	return had, nil
}
func (f *fakePhone) Launch(_ context.Context, id string) error {
	f.launched = append(f.launched, id)
	return f.startErr
}
func (f *fakePhone) AirswipePins(context.Context) (map[string]int, error) {
	return map[string]int{"wda": f.pin}, nil
}
func (f *fakePhone) Install(_ context.Context, file string) error {
	f.installed = append(f.installed, file)
	return nil
}

type fakeLink struct{ *fakePhone }

func (f fakeLink) Close() error { f.set(func() { f.closes++ }); return nil }

type fakeLease struct {
	f    *fakePhone
	lost chan struct{}
}

func (l fakeLease) Lost() <-chan struct{} { return l.lost }
func (l fakeLease) Release() error        { l.f.set(func() { l.f.releases++; l.f.held = false }); return nil }

type fakeDriver struct {
	f    *fakePhone
	done chan struct{}
}

func (d fakeDriver) Done() <-chan struct{} { return d.done }
func (d fakeDriver) Stop() error           { d.f.set(func() { d.f.stops++ }); return nil }
func (d fakeDriver) Call(_ context.Context, method, path string, body, out any) error {
	d.f.mu.Lock()
	defer d.f.mu.Unlock()
	var v any
	switch path {
	case "/wda/locked":
		v = d.f.locked
	case "/wda/activeAppInfo":
		if d.f.frontErr {
			return errors.New("no answer")
		}
		v = map[string]string{"bundleId": d.f.front}
	default:
		raw, _ := json.Marshal(body)
		d.f.calls = append(d.f.calls, method+" "+path+string(raw))
	}
	if out == nil {
		return nil
	}
	raw, _ := json.Marshal(v)
	return json.Unmarshal(raw, out)
}

func newTest(t *testing.T, blocked ...string) (*fakePhone, *Device) {
	f := newFake(t)
	var cfg config.Config
	cfg.Timeouts.WDAIdle.Duration = time.Hour
	cfg.Timeouts.TunnelGrace.Duration = time.Hour
	cfg.Apps.Blocked = blocked
	d := newDevice(registry.Device{UDID: "U", IP: "100.1.1.1", WDABundleID: "wda"}, registry.Registry{Dir: t.TempDir()}, cfg, f.connect, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { d.Close(context.Background()) })
	return f, d
}

func up(t *testing.T, d *Device) {
	t.Helper()
	if err := d.Up(context.Background(), UpOptions{}, func(Event) {}); err != nil {
		t.Fatal(err)
	}
}

func upAndReturn(t *testing.T, d *Device) {
	t.Helper()
	if err := d.Up(context.Background(), UpOptions{Return: true}, func(Event) {}); err != nil {
		t.Fatal(err)
	}
}

func send(d *Device, method, path, body string) (int, fault.Code) {
	w := httptest.NewRecorder()
	d.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	var e struct{ Code fault.Code }
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	return w.Code, e.Code
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("never happened: " + what)
}

func TestSkipsWhatIsNotNeeded(t *testing.T) {
	f, d := newTest(t)
	f.known = true
	up(t, d)
	if f.watches != 0 || f.checks != 0 {
		t.Fatalf("watches %d checks %d", f.watches, f.checks)
	}
	_ = d.Down(context.Background())
	if s := f.seen(); s != "" {
		t.Fatalf("touched the screen: %s", s)
	}
	f.missing = true // removed from the phone meanwhile
	up(t, d)
	if f.checks != 1 {
		t.Fatalf("checks %d", f.checks)
	}
	_ = d.Down(context.Background())
	f.startErr = errors.New("boom") // not because of the install
	if err := d.Up(context.Background(), UpOptions{}, func(Event) {}); err == nil || !strings.Contains(err.Error()+fmt.Sprint(errors.Unwrap(err)), "boom") || f.checks != 2 {
		t.Fatalf("%v, checks %d", err, f.checks)
	}
}

func TestBlockedAppsAreWatchedWithoutReturn(t *testing.T) {
	f, d := newTest(t, "com.bank.app")
	up(t, d)
	if f.watches != 1 {
		t.Fatal("not watched")
	}
	_ = d.Down(context.Background())
	if s := f.seen(); s != "" {
		t.Fatalf("touched the screen: %s", s)
	}
}

func TestUpUseDown(t *testing.T) {
	f, d := newTest(t)
	if _, code := send(d, "GET", "/status", ""); code != fault.NotUp {
		t.Fatalf("got %q", code)
	}
	upAndReturn(t, d)
	up(t, d) // does nothing
	if status, _ := send(d, "GET", "/screenshot", ""); status != 200 {
		t.Fatalf("got %d", status)
	}
	if err := d.Down(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.stops != 1 || f.releases != 1 || f.closes != 0 {
		t.Fatalf("stops %d releases %d closes %d", f.stops, f.releases, f.closes)
	}
	if !strings.Contains(f.seen(), `launchUnattached{"bundleId":"com.owner.app"}`) {
		t.Fatalf("did not return to the owner's app: %s", f.seen())
	}
	up(t, d)
	if f.connects != 1 {
		t.Fatalf("the tunnel was not reused: %d connects", f.connects)
	}
}

func TestReturnGoesHomeInsteadOfBlockedApp(t *testing.T) {
	f, d := newTest(t, "com.owner.app")
	upAndReturn(t, d)
	_ = d.Down(context.Background())
	if s := f.seen(); !strings.Contains(s, "/wda/homescreen") || strings.Contains(s, "launchUnattached") {
		t.Fatal(s)
	}
}

func TestLockedPhone(t *testing.T) {
	f, d := newTest(t)
	f.locked = true
	err := d.Up(context.Background(), UpOptions{}, func(Event) {})
	if fault.From(err).Code != fault.NeedsHuman || f.releases != 1 {
		t.Fatalf("got %v, releases %d", err, f.releases)
	}
	f.set(func() { f.locked = false })
	up(t, d)
	f.set(func() { f.locked = true })
	if status, code := send(d, "POST", "/session/1/wda/tap", "{}"); status != 423 || code != fault.NeedsHuman {
		t.Fatalf("got %d %s", status, code)
	}
	if status, _ := send(d, "GET", "/status", ""); status != 200 {
		t.Fatal("status must work while locked")
	}
	if strings.Contains(f.seen(), "tap") {
		t.Fatal("input reached a locked phone")
	}
}

func TestBlockedApps(t *testing.T) {
	f, d := newTest(t, "com.bank.app")
	up(t, d)
	launch := `{"bundleId":"com.bank.app"}`
	for name, c := range map[string]struct {
		front, method, path, body string
		want                      fault.Code
	}{
		"other app":            {"a", "GET", "/screenshot", "", ""},
		"launch other":         {"a", "POST", "/session/1/wda/apps/launch", `{"bundleId":"b"}`, ""},
		"launch":               {"a", "POST", "/session/1/wda/apps/launch", launch, fault.Blocked},
		"launch, case":         {"a", "POST", "/session/1/wda/apps/launch", `{"bundleId":"COM.bank.app"}`, fault.Blocked},
		"launch, escaped":      {"a", "POST", "/session/1/wda/apps/launch", `{"bundleId":"com.bank.app"}`, fault.Blocked},
		"launch, odd path":     {"a", "POST", "//wda/apps/launchUnattached", launch, fault.Blocked},
		"launch, broken JSON":  {"a", "POST", "/wda/apps/launchUnattached", `{"x" "com.bank.app"}`, fault.Blocked},
		"new session":          {"a", "POST", "/session", `{"capabilities":{"alwaysMatch":{"appium:bundleId":"com.bank.app"}}}`, fault.Blocked},
		"typing its name":      {"a", "POST", "/session/1/element/2/value", `{"text":"com.bank.app"}`, ""},
		"screenshot in front":  {"com.bank.app", "GET", "/screenshot", "", fault.Blocked},
		"typing in front":      {"com.bank.app", "POST", "/session/1/wda/keys", `{"value":["1"]}`, fault.Blocked},
		"stream in front":      {"com.bank.app", "GET", "/mjpeg", "", fault.Blocked},
		"leaving":              {"com.bank.app", "POST", "/wda/homescreen", "{}", ""},
		"video recording":      {"a", "POST", "/session/1/wda/video/start", "{}", fault.Blocked},
		"can't tell the front": {"", "GET", "/screenshot", "", fault.Blocked},
	} {
		t.Run(name, func(t *testing.T) {
			f.set(func() { f.front = c.front; f.calls = nil })
			_, code := send(d, c.method, c.path, c.body)
			if code != c.want {
				t.Fatalf("got %q, want %q", code, c.want)
			}
			if c.want != "" && f.seen() != "" {
				t.Fatalf("reached WDA: %s", f.seen())
			}
		})
	}
	f.set(func() { f.front = "a"; f.frontErr = true })
	if _, code := send(d, "GET", "/screenshot", ""); code != fault.Blocked {
		t.Fatalf("a failed check must refuse, got %q", code)
	}
}

func TestBlockedIfEitherSourceSeesIt(t *testing.T) {
	f, d := newTest(t, "com.bank.app")
	up(t, d)
	f.set(func() {
		f.front = homeScreen
		f.running = []string{"com.apple.chrono.WidgetRenderer-Default", "com.bank.app"}
	})
	if _, code := send(d, "GET", "/screenshot", ""); code != fault.Blocked {
		t.Fatalf("iOS sees it: got %q", code)
	}
	f.set(func() { f.front = "com.bank.app"; f.running = []string{"a"} })
	if _, code := send(d, "GET", "/screenshot", ""); code != fault.Blocked {
		t.Fatalf("WDA sees it: got %q", code)
	}
	f.set(func() { f.front = "a"; f.runningErr = errors.New("gone") })
	if _, code := send(d, "GET", "/screenshot", ""); code != fault.Blocked {
		t.Fatalf("iOS stopped reporting: got %q", code)
	}
}

func TestOwnersApp(t *testing.T) {
	f, d := newTest(t)
	for want, running := range map[string][]string{
		"a": {"a", "wda"},
		"":  {"com.apple.chrono.WidgetRenderer-Default", "wda"},
	} {
		f.running = running
		if got, err := d.ownersApp(f); got != want || err != nil {
			t.Errorf("%v: got %q, %v", running, got, err)
		}
	}
	f.running = []string{"a", "b"}
	if _, err := d.ownersApp(f); err == nil {
		t.Error("guessed between two apps")
	}
}

func TestStreamEndsWhenBlockedAppOpens(t *testing.T) {
	f, d := newTest(t, "com.bank.app")
	up(t, d)
	srv := httptest.NewServer(d)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/mjpeg")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	ended := make(chan struct{})
	go func() { _, _ = bufio.NewReader(resp.Body).ReadString('\n'); close(ended) }()
	f.set(func() { f.front = "com.bank.app" })
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream continued")
	}
}

func TestIdleReleasesButNotDuringRequest(t *testing.T) {
	f, d := newTest(t)
	d.cfg.Timeouts.WDAIdle.Duration = 50 * time.Millisecond
	up(t, d)
	ctx, cancel := context.WithCancel(context.Background())
	go d.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/slow", nil).WithContext(ctx))
	eventually(t, "request started", func() bool { return strings.Contains(f.seen(), "/slow") })
	time.Sleep(200 * time.Millisecond)
	if d.State().State != "up" {
		t.Fatal("released during a request")
	}
	cancel()
	eventually(t, "idle release", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.releases == 1 })
	if d.State().LastError != nil {
		t.Fatal("idle is not an error")
	}
}

func TestLostEndsRequestsAndConnection(t *testing.T) {
	for name, lose := range map[string]func(*fakePhone){
		"phone": func(f *fakePhone) { close(f.lost) },
		"wda":   func(f *fakePhone) { close(f.wdaDone) },
	} {
		t.Run(name, func(t *testing.T) {
			f, d := newTest(t)
			up(t, d)
			done := make(chan struct{})
			go func() {
				defer close(done)
				defer func() { _ = recover() }() // ReverseProxy aborts a cut answer this way
				d.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/slow", nil))
			}()
			eventually(t, "request started", func() bool { return strings.Contains(f.seen(), "/slow") })
			lose(f)
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("the request continued")
			}
			eventually(t, "closed", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.closes == 1 && f.releases == 1 })
			if s := d.State(); s.State != "down" || s.LastError == nil || s.LastError.Code != fault.Lost {
				t.Fatalf("%+v", s)
			}
		})
	}
}

func TestDownStopsStart(t *testing.T) {
	f, d := newTest(t)
	f.hang = true
	failed := make(chan error, 1)
	go func() { failed <- d.Up(context.Background(), UpOptions{}, func(Event) {}) }()
	eventually(t, "starting", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.lost != nil })
	if err := d.Down(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-failed; err == nil {
		t.Fatal("up succeeded")
	}
	if f.releases != 1 || f.closes != 1 || d.Busy() {
		t.Fatalf("not released: %d %d", f.releases, f.closes)
	}
}

func TestFailedStartReleases(t *testing.T) {
	f, d := newTest(t)
	f.startErr = errors.New("boom")
	var last Event
	err := d.Up(context.Background(), UpOptions{}, func(e Event) { last = e })
	if err == nil || fault.From(err).Step != "ready" || last.Status != "fail" || f.releases != 1 || f.closes != 1 {
		t.Fatalf("%v %+v %d %d", err, last, f.releases, f.closes)
	}
}

func TestManyAtOnceReleaseExactlyOnce(t *testing.T) {
	f, d := newTest(t)
	d.cfg.Timeouts.WDAIdle.Duration = 4 * time.Millisecond
	for range 60 {
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() { _ = d.Up(context.Background(), UpOptions{}, func(Event) {}) })
			wg.Go(func() { time.Sleep(4 * time.Millisecond); _ = d.Down(context.Background()) })
			wg.Go(func() { send(d, "GET", "/status", "") })
		}
		wg.Wait()
	}
	_ = d.Down(context.Background())
	eventually(t, "all released", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.stops == f.releases && !d.Busy() })
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.conflicts != 0 {
		t.Errorf("%d starts while we still held the lock", f.conflicts)
	}
	if f.stops == 0 || f.stops != f.releases {
		t.Fatalf("stops %d releases %d", f.stops, f.releases)
	}
}

func TestForward(t *testing.T) {
	f, d := newTest(t)
	if _, err := d.Forward(""); fault.From(err).Code != fault.NotUp {
		t.Fatalf("got %v", err)
	}
	up(t, d)
	for _, bad := range []string{"0.0.0.0:0", "192.168.1.2:0", ":0", "example.com:80"} {
		if _, err := d.Forward(bad); fault.From(err).Code != fault.Usage {
			t.Errorf("%s: got %v", bad, err)
		}
	}
	fw, err := d.Forward("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	get := func(change func(*http.Request)) int {
		r, _ := http.NewRequest("POST", fw.URL+"/session", strings.NewReader("{}"))
		change(r)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if s := get(func(*http.Request) {}); s != 200 {
		t.Fatalf("got %d", s)
	}
	f.set(func() { f.calls = nil })
	for name, change := range map[string]func(*http.Request){
		"web page":      func(r *http.Request) { r.Header.Set("Origin", "https://example.com") },
		"web page GET":  func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"DNS rebinding": func(r *http.Request) { r.Host = "evil.example" },
	} {
		if s := get(change); s != 400 || f.seen() != "" {
			t.Errorf("%s: got %d", name, s)
		}
	}
	_ = d.Down(context.Background())
	select {
	case <-fw.Ended():
	case <-time.After(3 * time.Second):
		t.Fatal("the port stayed open")
	}
}

// A start that arrives between losing the phone and releasing it must release it first.
func TestStartWhileEnding(t *testing.T) {
	f, d := newTest(t)
	up(t, d)
	d.op <- struct{}{} // keep everyone waiting
	started := make(chan error, 1)
	go func() { started <- d.Up(context.Background(), UpOptions{}, func(Event) {}) }()
	time.Sleep(50 * time.Millisecond) // the start is now first in line
	close(f.wdaDone)
	eventually(t, "ending", func() bool { return d.State().State == "down" })
	time.Sleep(50 * time.Millisecond) // and the release second
	<-d.op
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if f.conflicts != 0 {
		t.Fatal("tried to lock the phone while still holding it")
	}
}
