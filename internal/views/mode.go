package views

import "context"

// tickit runs as the public demo, or without the demo's parts (DM-12). A
// request's and a render's context says which, for the parts of pages
// and views that only the demo has: the notice, the first-visit hint, the
// report buttons and dialog, the guests' and the demo's admin tabs.

type privateKey struct{}

// WithoutDemo marks ctx as a render without the demo's parts.
func WithoutDemo(ctx context.Context) context.Context {
	return context.WithValue(ctx, privateKey{}, true)
}

// DemoOn reports whether ctx renders the demo's parts: true unless
// WithoutDemo marked it.
func DemoOn(ctx context.Context) bool {
	off, _ := ctx.Value(privateKey{}).(bool)
	return !off
}

// AdminMode is what /admin says of the instance (DM-12.9): whether it
// runs the demo, and whether its database is a demo's (DM-13).
type AdminMode struct {
	Demo, DemoDB bool
}

// Text says it in words.
func (m AdminMode) Text() string {
	mode := "Runs without the demo"
	if m.Demo {
		mode = "Runs as the public demo"
	}
	if m.DemoDB {
		return mode + ", on a demo's database."
	}
	return mode + ", on a database that is not a demo's."
}
