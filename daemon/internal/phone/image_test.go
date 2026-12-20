package phone

import "testing"

func TestCryptexImage(t *testing.T) {
	for v, want := range map[[2]int64]bool{{18, 6}: false, {26, 3}: false, {26, 4}: true, {26, 5}: true, {27, 0}: true} {
		if cryptexImage(v[0], v[1]) != want {
			t.Errorf("iOS %d.%d: want %v", v[0], v[1], want)
		}
	}
}
