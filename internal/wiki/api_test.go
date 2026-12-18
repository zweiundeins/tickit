package wiki

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/zweiundeins/tickit/internal/access"
)

// FR-158.4: an append adds its blocks after the head's as one commit;
// an editor's commit made before it rebases over it, appends at once all
// land, a blank head is replaced, and a Viewer, a stranger and the trash
// are refused.
func TestAppendDocument(t *testing.T) {
	e := newEnv(t)
	space, home := e.space("LOG", false)
	page := e.page(member, CreatePage{Space: space, Parent: home, Title: "Website", Doc: paras("First")})
	base := e.docState(page).Version

	e.must(AppendDocument{By: e.by(member), Page: page, Doc: paras("Second")})
	// The editor's commit at the old version goes in front of "First".
	if a := e.commit(member, page, base, "r1", steps(insert(1, ">"))); a != Applied {
		t.Fatalf("a commit on the version before the append: %v", a)
	}
	if want := string(paras(">First", "Second")); e.head(page) != want {
		t.Errorf("head %s, want %s", e.head(page), want)
	}

	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(1)
		cmd := AppendDocument{By: e.by(member), Page: page, Doc: paras("Entry " + string(rune('a'+i)))}
		go func() {
			defer wg.Done()
			if err := e.do(cmd); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	for i := range 10 {
		if !strings.Contains(e.head(page), `"Entry `+string(rune('a'+i))+`"`) {
			t.Errorf("entry %d is lost: %s", i, e.head(page))
		}
	}

	blank := e.page(member, CreatePage{Space: space, Parent: home, Title: "Blank"})
	e.must(AppendDocument{By: e.by(member), Page: blank, Doc: paras("Only")})
	if want := string(paras("Only")); e.head(blank) != want {
		t.Errorf("a blank page appended to: %s", e.head(blank))
	}

	if msg := refusal(t, e.do(AppendDocument{By: e.by(member), Page: page, Doc: paras()})); !strings.Contains(msg, "Write something") {
		t.Errorf("nothing to append: %q", msg)
	}
	var denial *access.Denial
	if err := e.do(AppendDocument{By: e.by(viewer), Page: page, Doc: paras("x")}); !errors.As(err, &denial) {
		t.Errorf("a Viewer appended: %v", err)
	}
	if err := e.do(AppendDocument{By: e.by(rainy), Page: page, Doc: paras("x")}); !errors.Is(err, access.ErrNotFound) {
		t.Errorf("a stranger appended: %v", err)
	}
	e.must(TrashPage{By: e.by(member), Page: blank})
	if msg := refusal(t, e.do(AppendDocument{By: e.by(member), Page: blank, Doc: paras("x")})); !strings.Contains(msg, "trash") {
		t.Errorf("an append to the trash: %q", msg)
	}
}

// FR-158.1: a space's pages by title without case, a page at a time, and
// a page by its title.
func TestListingAndTitles(t *testing.T) {
	e := newEnv(t)
	space, home := e.space("LOG", true)
	for _, title := range []string{"beta", "Alpha", "gamma"} {
		e.page(member, CreatePage{Space: space, Parent: home, Title: title})
	}
	var titles []string
	after, afterID := "", ""
	for {
		var list []Listed
		e.View(t, func(tx *sql.Tx) (err error) {
			list, err = Listing(context.Background(), tx, space, after, afterID, 2)
			return err
		})
		if len(list) == 0 {
			break
		}
		for _, l := range list {
			titles = append(titles, l.Title)
		}
		last := list[len(list)-1]
		after, afterID = ListingKey(last.Title), last.ID
	}
	if got := strings.Join(titles, ","); got != "Alpha,beta,gamma,LOG space" {
		t.Errorf("listing %s", got)
	}
	e.View(t, func(tx *sql.Tx) error {
		if _, err := PageIDByTitle(context.Background(), tx, space, " ALPHA "); err != nil {
			t.Errorf("by title: %v", err)
		}
		if _, err := PageIDByTitle(context.Background(), tx, space, "delta"); !errors.Is(err, access.ErrNotFound) {
			t.Errorf("a missing title: %v", err)
		}
		return nil
	})
}
