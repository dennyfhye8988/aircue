package phone

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/danielpaulus/go-ios/ios/appservice"

	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
)

func TestExplainLaunch(t *testing.T) {
	ios := func(code int64) error { // as go-ios wraps it
		return fmt.Errorf("start: %w", &appservice.Error{Domain: "com.apple.dt.CoreDeviceError", Code: 10002, Underlying: &appservice.Error{Domain: "FBSOpenApplicationErrorDomain", Code: code, Reason: "Because."}})
	}
	for code, want := range map[int64]struct {
		code fault.Code
		text string
	}{3: {fault.NeedsHuman, "trust"}, 7: {fault.NeedsHuman, "locked"}, 4: {fault.Internal, "Because."}} {
		if e := fault.From(ExplainLaunch(ios(code))); e.Code != want.code || !strings.Contains(e.Message, want.text) {
			t.Errorf("%d: got %s, %s", code, e.Code, e.Message)
		}
	}
	other := errors.New("lost")
	if ExplainLaunch(other) != other || ExplainLaunch(nil) != nil {
		t.Error("changed another error")
	}
}
