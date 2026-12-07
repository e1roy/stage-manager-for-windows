package app

import "github.com/egoist/mygo/ui"

// surfaces are those mounted in the tests, most of them by Testers long
// gone: a redraw of one of those asks nothing of anyone.
var surfaces []*surface

func init() { onMount = func(v *surface) { surfaces = append(surfaces, v) } }

// frame draws every window again and runs a frame, as a Tester's Frame ran
// the views before MyGo 1.0: the tests change the app's state by hand,
// without the redraw the app asks for with each change.
func frame(tt *ui.Tester) {
	for _, v := range surfaces {
		v.redraw()
	}
	tt.Frame()
}
