package web_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/web"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// NFR-04.2, FR-123, FR-124.2, NFR-27.1: a logout, a deactivation and an
// erasure end the account's open streams at once, not at the stream's
// next check of its login.
func TestLoginEndsStreamsAtOnce(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(t *testing.T, e *webtest.Env, admin, bea *http.Client, id string)
	}{
		{"logout", func(t *testing.T, e *webtest.Env, _, bea *http.Client, _ string) {
			if code, _ := webtest.Post(t, bea, e.URL+"/cmd/logout", ``); code != http.StatusOK {
				t.Fatalf("logout: %d", code)
			}
		}},
		{"deactivate", func(t *testing.T, e *webtest.Env, admin, _ *http.Client, id string) {
			if code, body := act(t, e, admin, "/cmd/admin/active", "tab1", map[string]any{"account": id, "active": false}); code != http.StatusNoContent {
				t.Fatalf("deactivate: %d %s", code, body)
			}
		}},
		{"erase", func(t *testing.T, e *webtest.Env, admin, _ *http.Client, id string) {
			if code, body := act(t, e, admin, "/cmd/admin/erase", "tab1", map[string]any{"account": id}); code != http.StatusNoContent {
				t.Fatalf("erase: %d %s", code, body)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := webtest.StartWith(t, webtest.Options{Configure: web.SlowLoginCheck})
			e.Account(t, "ada@example.com", "correct horse battery", people.Admin)
			id := e.Account(t, "bea@example.com", "correct horse battery", people.NoRole)
			admin, bea := webtest.Client(t), webtest.Client(t)
			e.Login(t, admin, "ada@example.com", "correct horse battery")
			e.Login(t, bea, "bea@example.com", "correct horse battery")
			events := webtest.Listen(t, bea, e.URL+"/stream?tab=tab7", nil)
			webtest.Next(t, events, `"_outcomes"`)
			tc.end(t, e, admin, bea, id)
			deadline := time.After(5 * time.Second)
			for {
				select {
				case _, ok := <-events:
					if !ok {
						return
					}
				case <-deadline:
					t.Fatal("the account's stream outlived its login")
				}
			}
		})
	}
}

// FR-123.2: a logout leaves the streams of the account's other sessions
// open.
func TestLogoutKeepsOtherSessions(t *testing.T) {
	e := webtest.StartWith(t, webtest.Options{Configure: web.SlowLoginCheck})
	e.Account(t, "bea@example.com", "correct horse battery", people.NoRole)
	here, there := webtest.Client(t), webtest.Client(t)
	e.Login(t, here, "bea@example.com", "correct horse battery")
	e.Login(t, there, "bea@example.com", "correct horse battery")
	events := webtest.Listen(t, there, e.URL+"/stream?tab=tab7", nil)
	webtest.Next(t, events, `"_outcomes"`)
	if code, _ := webtest.Post(t, here, e.URL+"/cmd/logout", ``); code != http.StatusOK {
		t.Fatalf("logout: %d", code)
	}
	deadline := time.After(time.Second)
	for {
		select {
		case _, ok := <-events:
			if !ok {
				t.Fatal("a logout ended another session's stream")
			}
		case <-deadline:
			return
		}
	}
}
