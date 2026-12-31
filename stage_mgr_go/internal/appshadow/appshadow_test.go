package appshadow

import (
	"math"
	"strings"
	"testing"
)

func TestFor(t *testing.T) {
	for _, exe := range []string{`E:\Program Files (x86)\WXWork\WXWork.exe`, "wxwork"} {
		if For(exe, "WeWorkWindow") == nil {
			t.Errorf("no shadow for %q", exe)
		}
	}
	// Another window of the app, a helper of it, an app that has the
	// standard shadow, and one that cannot be told.
	for _, w := range [][2]string{{"WXWork.exe", "Other"}, {"WXWorkWeb.exe", "WeWorkWindow"}, {"Weixin.exe", "Qt51514QWindowIcon"}, {"", ""}} {
		if For(w[0], w[1]) != nil {
			t.Errorf("a shadow for %v", w)
		}
	}
}

func TestTable(t *testing.T) {
	seen := map[[2]string]bool{}
	for _, s := range table {
		k := [2]string{s.Exe, s.Class}
		if seen[k] || s.Exe == "" || s.Class == "" || s.Exe != strings.ToLower(s.Exe) || strings.HasSuffix(s.Exe, ".exe") {
			t.Errorf("entry %v is listed twice, or not as For looks it up", k)
		}
		seen[k] = true
		for _, l := range []Look{s.Active, s.Inactive} {
			if l.Key <= 0 || l.Key > 1 || l.Blur <= 0 || l.Rim < 0 || l.Rim > 1 {
				t.Errorf("%v: no such shadow as %+v", k, l)
			}
		}
	}
}

// TestMeasured holds the entries to what was measured on the screen over
// white, at 200%: distance from the frame in pixels, and the value there.
func TestMeasured(t *testing.T) {
	type at struct{ d, v float64 }
	wecom := For("wxwork", "WeWorkWindow")
	for _, c := range []struct {
		name              string
		look              Look
		side, top, bottom []at
	}{
		{"WeCom active", wecom.Active,
			[]at{{2, 237}, {4, 240}, {6, 243.5}, {8, 246}, {12, 250}, {16, 253}, {24, 255}},
			[]at{{2, 251}, {4, 253}, {6, 254}, {8, 255}},
			[]at{{2, 218}, {4, 221}, {6, 224}, {8, 226}, {12, 234}, {16, 240}, {20, 246}, {24, 251}, {32, 255}}},
		{"WeCom inactive", wecom.Inactive,
			[]at{{2, 245}, {4, 247}, {6, 250.5}, {8, 252}, {12, 254}, {16, 255}},
			[]at{{2, 253}, {4, 254}, {6, 255}},
			[]at{{2, 231}, {4, 235}, {6, 238}, {8, 241}, {12, 248}, {16, 252}, {20, 255}}},
	} {
		check := func(where string, ps []at, y float32) {
			for _, p := range ps {
				d := (p.d+0.5)/2 - float64(c.look.Grow) - float64(y)
				s := float64(c.look.Key) * 0.5 * math.Erfc(d/(float64(c.look.Blur)/2)/math.Sqrt2)
				if got := 255 * (1 - s); math.Abs(got-p.v) > 1.6 {
					t.Errorf("%s, %s at %v: %.1f, measured %v", c.name, where, p.d, got, p.v)
				}
			}
		}
		check("beside", c.side, 0)
		check("above", c.top, -c.look.Y)
		check("below", c.bottom, c.look.Y)
	}
}
