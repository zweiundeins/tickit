package web_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// collect reads a stream into a log the test reads at any time.
func collect(events <-chan string) func() string {
	var mu sync.Mutex
	var b strings.Builder
	go func() {
		for ev := range events {
			mu.Lock()
			b.WriteString(ev)
			mu.Unlock()
		}
	}()
	return func() string { mu.Lock(); defer mu.Unlock(); return b.String() }
}

// eventually waits until log has want.
func eventually(t *testing.T, name string, log func() string, want string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if strings.Contains(log(), want) {
			return
		}
	}
	t.Fatalf("%s: no frame with %q in 5s", name, want)
}

// FR-59, NFR-01, MP-11: the home page's projects and spaces are one view
// for all readers of the same rights, and what reads the person (their
// issues, edits and views) is a view of each person's own. Two guests
// share one render, two accounts of a closed project and space another,
// and neither part shows a reader what is not theirs.
func TestHomeSharedAndPersonal(t *testing.T) {
	w := newEmbedWorld(t)
	e := w.e
	staff2 := e.Account(t, "staff2@example.com", "another long password", people.NoRole)
	space := tracker.NewID()
	e.Do(t, wiki.CreateSpace{By: wikiBy(w.ada, "s1"), ID: space, Home: tracker.NewID(), Key: "HUSH", Name: "Hushed space"})
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		var staff string // the member of newEmbedWorld
		if err := tx.QueryRow(`SELECT person_id FROM accounts WHERE email = 'staff@example.com'`).Scan(&staff); err != nil {
			return err
		}
		for _, p := range []string{staff, staff2} {
			if err := access.SetMember(tx, access.SpaceScope(space), p, access.Viewer, w.ada.ID, time.Now()); err != nil {
				return err
			}
		}
		return access.SetMember(tx, access.ProjectScope(w.sec), staff2, access.Member, w.ada.ID, time.Now())
	}))
	secret := w.secIssue(t)
	e.Do(t, tracker.Assign{By: wikiBy(w.ada, "a1"), Issue: secret, Seen: 1 << 40, Assignee: staff2})
	guest2, member2 := webtest.Client(t), webtest.Client(t)
	webtest.Get(t, guest2, e.URL+"/")
	e.Login(t, member2, "staff2@example.com", "another long password")

	type reader struct {
		name   string
		c      *http.Client
		member bool
		log    func() string
	}
	readers := []reader{{"guest", w.guest, false, nil}, {"guest2", guest2, false, nil}, {"member", w.member, true, nil}, {"member2", member2, true, nil}}
	for i := range readers {
		readers[i].log = collect(webtest.Listen(t, readers[i].c, e.URL+"/stream?tab=h"+string(rune('a'+i))+"&v=home:,home-scopes:", nil))
	}
	for _, r := range readers {
		eventually(t, r.name, r.log, `id="home-work"`)
		eventually(t, r.name, r.log, `id="home-scopes"`)
		eventually(t, r.name, r.log, `href="/projects/WEB"`)
		eventually(t, r.name, r.log, `href="/spaces/ENG"`)
		if r.member {
			eventually(t, r.name, r.log, `href="/projects/SEC"`)
			eventually(t, r.name, r.log, `href="/spaces/HUSH"`)
		}
	}
	// What the person was assigned shows in their own view alone, not in
	// that of another reader of the same rights.
	eventually(t, "member2", readers[3].log, "The secret plan")
	for _, r := range readers {
		log := r.log()
		if !r.member && (strings.Contains(log, "/projects/SEC") || strings.Contains(log, "/spaces/HUSH") || strings.Contains(log, "Hushed space")) {
			t.Errorf("NFR-01: %s's home shows the closed project or space", r.name)
		}
		if r.name != "member2" && strings.Contains(log, "The secret plan") {
			t.Errorf("NFR-01: %s's home shows the member's assigned issue", r.name)
		}
	}

	scopeKeys := func() map[string]int64 {
		out := map[string]int64{}
		for k, n := range e.Hub.Stats().RendersByKey {
			if strings.HasPrefix(k, "home-scopes:") {
				out[k] = n
			}
		}
		return out
	}
	before := scopeKeys()
	if len(before) != 2 {
		t.Fatalf("MP-11: %d keys of home-scopes for two sets of rights: %v", len(before), before)
	}
	for k := range before {
		if n := len(e.Hub.Watchers(k)); n != 2 {
			t.Errorf("MP-11: %s has %d watchers, not the two readers of its rights", k, n)
		}
	}
	homes := 0
	for k := range e.Hub.Stats().RendersByKey {
		if strings.HasPrefix(k, "home:") {
			homes++
			if n := len(e.Hub.Watchers(k)); n != 1 {
				t.Errorf("%s, a person's own view, has %d watchers", k, n)
			}
		}
	}
	if homes != 4 {
		t.Errorf("%d personal home views for four people", homes)
	}

	// A new issue renders each shared view once, for both its readers.
	e.Do(t, tracker.CreateIssue{By: wikiBy(w.ada, "i9"), Project: w.web, Type: tracker.Task, Summary: "A third"})
	for _, r := range readers {
		eventually(t, r.name, r.log, "3 open issues")
	}
	time.Sleep(50 * time.Millisecond)
	for k, n := range scopeKeys() {
		if n-before[k] != 1 {
			t.Errorf("MP-11: %s rendered %d times for one change, not once", k, n-before[k])
		}
	}
}
