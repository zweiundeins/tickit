package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/sqlite"

	"github.com/zweiundeins/tickit/internal/tokens"
)

// FR-151.14, FR-153.4: a stop whose requests outlast the shutdown's time
// still stores the tokens' last uses.
func TestShutdownStoresTokenUses(t *testing.T) {
	old := shutdownTimeout
	shutdownTimeout = 200 * time.Millisecond
	t.Cleanup(func() { shutdownTimeout = old })
	db := filepath.Join(t.TempDir(), "tickit.db")
	s := startServe(t, "-db", db, "-operator", operator, "-api", "-limits", "private")
	createAccount(t, "ada", "-db", db)

	tok, hash := tokens.New()
	d, err := sqlite.Open(context.Background(), db, sqlite.Options{Readers: 1})
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.W.Exec(`INSERT INTO api_tokens (person_id, hash, name, write, created_at) SELECT person_id, ?, 'test', 1, ? FROM accounts WHERE username = 'ada'`, hash, time.Now().Unix())
	d.Close()
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", s.url+"/api/v1/projects", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/projects: %d", res.StatusCode)
	}

	// A write whose body never arrives holds the shutdown past its time.
	conn, err := net.Dial("tcp", strings.TrimPrefix(s.url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	fmt.Fprintf(conn, "POST /api/v1/issues HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nContent-Length: 1000\r\n\r\n{", tok)
	time.Sleep(100 * time.Millisecond)
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.log.String(), "msg=shutdown") {
		t.Logf("the shutdown did not run out of time:\n%s", s.log)
	}
	if n := count(t, db, `SELECT count(*) FROM api_tokens WHERE last_used_at IS NOT NULL`); n != 1 {
		t.Errorf("%d tokens with a last use, want 1\n%s", n, s.log)
	}
}
