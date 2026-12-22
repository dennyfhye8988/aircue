package phone

import (
	"context"
	"errors"

	"github.com/danielpaulus/go-ios/ios/appservice"

	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
)

// Launch opens an app. If it is open already, it only comes to the front. It starts the app in the
// background first: if iOS refuses that, as before the developer is trusted, the phone shows
// nothing. Opening it on screen would show an alert every time.
func (s *Session) Launch(ctx context.Context, bundleID string) error {
	_, err := within(ctx, func() (struct{}, error) {
		c, err := appservice.New(s.Device)
		if err != nil {
			return struct{}{}, err
		}
		defer c.Close()
		background := map[string]any{"ActivateSuspended": uint64(1), "__ActivateSuspended": uint64(1)}
		for _, options := range []map[string]any{background, {}} {
			if _, err := c.LaunchApp(bundleID, nil, map[string]any{}, options, false); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	return ExplainLaunch(err)
}

// ExplainLaunch says what to do if iOS refused to open the airswipe app. Other errors stay as they are.
func ExplainLaunch(err error) error {
	const domain = "FBSOpenApplicationErrorDomain"
	var e *appservice.Error
	switch {
	case !errors.As(err, &e):
		return err
	case e.Has(domain, 3): // "Security". Also for a bad signature, but airswipe checks that itself
		return fault.New(fault.NeedsHuman, "the iPhone doesn't trust the developer of the airswipe app yet",
			"on the iPhone, open Settings > General > VPN & Device Management, tap the Apple account under Developer App, and tap Trust. The iPhone needs internet for that. If it is trusted already, run `airswipe install`")
	case e.Has(domain, 7):
		return fault.New(fault.NeedsHuman, "the phone is locked", "unlock the phone and try again")
	}
	return fault.New(fault.Internal, "iOS didn't open the airswipe app: "+e.Error(), "run `airswipe doctor`")
}
