package views

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/tokens"
)

// FR-153.3: Create and Revoke change the token's signals only when their
// op goes out, so a click while one is pending keeps a new token on the
// page; the Revoke buttons are busy meanwhile.
func TestTokenActionsGuarded(t *testing.T) {
	for name, expr := range map[string]string{"create": tokCreate, "revoke": tokRevoke} {
		i := strings.Index(expr, "$_tok.secret = ''")
		if i < 0 || !strings.Contains(expr[:i], tokIdle+"(") {
			t.Errorf("%s clears the secret before its op's guard: %s", name, expr)
		}
	}
	var b bytes.Buffer
	list := AccountTokens{List: []tokens.Info{{ID: 1, Name: "ci", Created: time.Now()}}, Now: time.Now()}
	if err := TokenList(list).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `data-attr:aria-busy="`) {
		t.Error("a Revoke button has no busy state")
	}
}
