package views

import (
	"strconv"
	"time"

	"github.com/zweiundeins/tickit/internal/tokens"
)

// AccountTokens is an account's personal API tokens (FR-153), on its
// account page with -api: the list, which the view api-tokens: renders
// again, and the form that creates one.
type AccountTokens struct {
	List []tokens.Info
	Now  time.Time
}

// TokensID is the id of the list's live region.
const TokensID = "account-tokens-list"

// tokenAgain is what a create sent again says: the first answer, which
// held the token, did not arrive (FR-153.3).
const tokenAgain = "Token created. If you did not copy it, revoke it and create another."

// The tokens' actions share one op. The new token arrives in the create
// action's answer as $_tok.secret (never in a frame or the tab's row),
// and "I copied it" clears it from the page.
var (
	tokSignals = `{_tok: {op: '', kind: '', ok: false, msg: '', field: '', name: '', perm: 'read', expiry: '90', secret: '', again: false}}`
	tokCreate  = tokIdle + `($_tok.field = '', $_tok.msg = '', $_tok.secret = '', $_tok.again = false, $_tok.kind = 'create', ` +
		Act("_tok.op", "/cmd/tokens/create", "name: $_tok.name, write: $_tok.perm === 'write', expiry: $_tok.expiry") + `)`
	tokSettled = Settle("_tok.op", "$_tok.ok = o.ok, $_tok.msg = o.ok ? ($_tok.kind === 'revoke' ? 'Token revoked. Its next call is refused.' : '') : o.msg, "+
		"$_tok.field = o.ok ? '' : (o.field || ''), o.ok && $_tok.kind === 'create' && ($_tok.name = ''), o.field && document.getElementById({name: 'tok-name', expiry: 'tok-expiry'}[o.field])?.focus()")
	tokFailed = Failed("_tok.op")
	tokBusy   = Busy("_tok.op")
	tokText   = `$_tok.again ? '` + tokenAgain + `' : $_tok.secret ? 'Token created. Copy it now: it is not shown again.' : ($_tok.field ? '' : $_tok.msg)`
	tokKind   = `$_tok.again || $_tok.secret ? 'ok' : $_tok.msg && !$_tok.field ? ($_tok.ok ? 'ok' : 'refused') : false`
	tokShown  = `$_tok.secret !== ''`
	// tokFocus moves the focus to the copy button as the token arrives.
	tokFocus  = `$_tok.secret && requestAnimationFrame(() => el.querySelector('sb-copy-button')?.shadowRoot?.getElementById('b')?.focus())`
	tokForget = `$_tok.secret = '', document.getElementById('tok-name')?.focus()`
	tokRevoke = Ask("Revoke this token? Scripts and agents that use it are refused from their next call.", "Revoke",
		tokIdle+`($_tok.secret = '', $_tok.again = false, $_tok.kind = 'revoke', `+Act("_tok.op", "/cmd/tokens/revoke", "token: +el.dataset.token")+`)`)
	// tokIdle guards what an action clears: only when Act sends it.
	tokIdle = `$_tok.op === '' && `
)

// tokenDay is a day as the list says it.
func tokenDay(t time.Time) string { return t.In(zurich).Format("2 Jan 2006") }

// tokenHour is a last use to the hour (FR-153.4).
func tokenHour(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return t.In(zurich).Truncate(time.Hour).Format("2 Jan 2006, 15:00")
}

func tokenExpiry(t tokens.Info, now time.Time) string {
	switch {
	case t.Expires.IsZero():
		return "never expires"
	case t.Expired(now):
		return "expired " + tokenDay(t.Expires)
	}
	return "expires " + tokenDay(t.Expires)
}

func tokenID(t tokens.Info) string { return strconv.FormatInt(t.ID, 10) }
