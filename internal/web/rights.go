package web

import (
	"context"
	"slices"
	"strings"

	"github.com/zweiundeins/lith/sqlite"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// rights is what a reader may read of the tracker in a view that shows
// issues of many projects: the chips and issue lists of a page, a
// description or a comment (docs/security.md, "Chips and issue lists").
// A view's key names them (key), so readers of the same rights share its
// renders: the closed projects the reader reads, and whether they read the
// open ones, which each render lists anew, so a new open project needs no
// new key. A change of membership makes the views again (rescope).
type rights struct {
	closed []string
	open   bool
}

// readerRights are the actor's rights now.
func readerRights(ctx context.Context, q sqlite.Querier, actor people.Person) (rights, error) {
	reads, err := tracker.Readable(ctx, q, actor)
	if err != nil {
		return rights{}, err
	}
	open, err := tracker.OpenProjects(ctx, q)
	if err != nil {
		return rights{}, err
	}
	r := rights{open: true}
	for _, id := range open {
		if !slices.Contains(reads, id) {
			r.open = false
		}
	}
	for _, id := range reads {
		if !slices.Contains(open, id) {
			r.closed = append(r.closed, id)
		}
	}
	return r, nil
}

// key names the rights in a view's key.
func (r rights) key() string {
	k := hashOf(strings.Join(r.closed, ","))
	if !r.open {
		return "x" + k
	}
	return "r" + k
}

// readable are the projects the rights read, in q's read.
func (r rights) readable(ctx context.Context, q sqlite.Querier) ([]string, error) {
	if !r.open {
		return r.closed, nil
	}
	open, err := tracker.OpenProjects(ctx, q)
	if err != nil {
		return nil, err
	}
	return append(open, r.closed...), nil
}

// can is readable as a test of one project.
func (r rights) can(ctx context.Context, q sqlite.Querier) (func(project string) bool, error) {
	ids, err := r.readable(ctx, q)
	if err != nil {
		return nil, err
	}
	return func(project string) bool { return slices.Contains(ids, project) }, nil
}

// actorCan is can of the actor's rights now, for a document.
func actorCan(ctx context.Context, q sqlite.Querier, actor people.Person) (func(project string) bool, error) {
	rt, err := readerRights(ctx, q, actor)
	if err != nil {
		return nil, err
	}
	return rt.can(ctx, q)
}
