#!/usr/bin/env bash
#
# Checks a built binary, as production runs it (-secure, no -dev), over
# HTTP from outside (docs/security.md): the security headers and noindex
# on pages, robots.txt, the session cookie's flags, no debug or
# development route, a cross-site POST and a POST without Datastar's
# header refused with 403, and the stream's views refused without a tab, or
# without a login (DM-14). MODE is the mode the host runs, demo or private:
# the script fails when the site answers in the other (DM-12.8).
#
#   bash deploy/security-smoke.sh ./tickit demo|private
#   bash deploy/security-smoke.sh https://tickit.zweiundeins.gmbh demo   a running site, without the log check
set -euo pipefail
tmp=$(mktemp -d)
pid=
trap '[[ -n $pid ]] && kill -9 "$pid" 2>/dev/null; rm -rf "$tmp"' EXIT
fail() { echo "!! $*" >&2; [[ -f $tmp/log ]] && tail -n 20 "$tmp/log" >&2; exit 1; }
MODE=${2:-}
case $MODE in
demo) modeflags=(-demo) ;;
private) modeflags=(-operator "Security smoke test, ops@example.com" -api) ;;
*) fail "usage: security-smoke.sh ./tickit|URL demo|private" ;;
esac

if [[ "${1:-}" =~ ^https?:// ]]; then
	URL=${1%/}
else
	BIN=$(realpath "${1:-./tickit}")
	PORT=${PORT:-17305}
	URL=http://127.0.0.1:$PORT
	"$BIN" serve -addr "127.0.0.1:$PORT" -metrics "127.0.0.1:$((PORT + 100))" -db "$tmp/tickit.db" -secure "${modeflags[@]}" 2>"$tmp/log" &
	pid=$!
	for ((i = 0; i < 100; i++)); do
		curl -fsS "$URL/healthz" >/dev/null 2>&1 && break
		sleep 0.1
	done
fi

# DM-12.8, DM-14.1: / is a guest's page on the demo, and a way to the login page without it.
answer=$(curl -sS -o /dev/null -w '%{http_code} %{redirect_url}' "$URL/")
case $MODE in
demo) [[ $answer == 200* ]] || fail "/ answers $answer, not the demo's page for a guest" ;;
private) [[ $answer == "303 "*"/login?next=%2F" ]] || fail "/ answers $answer, not the way to the login page" ;;
esac

for path in / /privacy /login /projects /spaces /no/such/page; do
	h=$(curl -sS -D - -o /dev/null "$URL$path")
	for want in "content-security-policy: .*frame-ancestors 'none'" "content-security-policy: .*'nonce-" "strict-transport-security: max-age=" \
		"x-content-type-options: nosniff" "referrer-policy: " "cross-origin-opener-policy: same-origin" "x-robots-tag: noindex, nofollow"; do
		grep -qiE "^$want" <<<"$h" || fail "$path lacks $want"
	done
	if c=$(grep -i '^set-cookie:' <<<"$h"); then
		grep -qi '__Host-sid=' <<<"$c" && grep -qi 'secure' <<<"$c" && grep -qi 'httponly' <<<"$c" && grep -qi 'samesite=lax' <<<"$c" && grep -qi 'path=/' <<<"$c" ||
			fail "$path sets a cookie without __Host-, Secure, HttpOnly, SameSite=Lax, Path=/: $c"
	fi
done
[[ "$(curl -fsS "$URL/robots.txt")" == $'User-agent: *\nAllow: /$\nDisallow: /' ]] || fail "robots.txt"

# Without a login, a private site sends every path to the login page.
unknown=404
[[ $MODE == private ]] && unknown=303
for path in /debug/pprof/ /debug/vars /debug/pprof/heap /reload /hotreload /metrics /auth/test-session /auth/clear-cookies; do
	code=$(curl -s -o /dev/null -w '%{http_code}' "$URL$path")
	[[ $code == "$unknown" ]] || fail "$path answers $code in production"
done
code=$(curl -s -o /dev/null -w '%{http_code}' "$URL/static/datastar-inspector.js")
[[ $code == 404 ]] || fail "/static/datastar-inspector.js answers $code in production"
grep -rqi 'inspector' <(curl -fsS "$URL/") && fail "the page loads an inspector"

body='{"tab":"tab1","op":"op1","name":"Mallory"}'
for hdr in "Sec-Fetch-Site: cross-site" "Origin: https://evil.example" "X-None: 1"; do
	code=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H "$hdr" -H 'Datastar-Request: true' -H 'Content-Type: application/json' -d "$body" "$URL/cmd/people/rename")
	[[ $code == 403 ]] || fail "a POST with $hdr answers $code"
done
code=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H 'Sec-Fetch-Site: same-origin' -H 'Content-Type: application/json' -d "$body" "$URL/cmd/people/rename")
[[ $code == 403 ]] || fail "a POST without Datastar's header answers $code"
if [[ $MODE == demo ]]; then
	code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 2 "$URL/stream?v=admin-demo:")
	[[ $code == 400 ]] || fail "a stream without a tab answers $code"
else
	frame=$(curl -sS --max-time 2 "$URL/stream?tab=t1&v=admin-accounts:") || fail "a stream without a login does not answer"
	grep -q '"_revoked":true' <<<"$frame" || fail "a stream without a login does not lead to the login page"
	code=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H 'Sec-Fetch-Site: same-origin' -H 'Datastar-Request: true' -H 'Content-Type: application/json' \
		-H 'Tab-Id: tab1' -H 'Op-Id: op1' -d "$body" "$URL/cmd/people/rename")
	[[ $code == 401 ]] || fail "an action without a login answers $code"
fi
# FR-151.1, FR-151.2: the API without a token: 401 with the private
# binary, which runs -api here; 404 on the demo, which refuses it.
if [[ -n $pid ]]; then
	want=401
	[[ $MODE == demo ]] && want=404
	for req in "GET /api/v1/projects" "POST /mcp"; do
		h=$(curl -sS -D - -o /dev/null -X "${req% *}" -H 'Cookie: __Host-sid=x' -H 'Content-Type: application/json' -d '{}' "$URL${req#* }")
		code=$(head -n1 <<<"$h" | awk '{print $2}')
		[[ $code == "$want" ]] || fail "$req without a token answers $code"
		grep -qi '^set-cookie:' <<<"$h" && fail "$req sets a cookie"
		grep -qi '^access-control-' <<<"$h" && fail "$req carries CORS headers"
	done
	out=$(timeout 10 "$BIN" serve -demo -api -addr 127.0.0.1:0 -metrics '' -db "$tmp/refused.db" 2>&1) && fail "serve takes -api with -demo"
	grep -q 'cannot run with -demo' <<<"$out" || fail "serve -demo -api: $out"
fi
if [[ -n $pid ]]; then
	grep -qiE 'password|__Host-sid=' "$tmp/log" && fail "the log holds a password or a cookie"
	kill -TERM "$pid"
	wait "$pid" 2>/dev/null || true
	pid=
fi
echo ">> ok ($MODE): headers, cookie, robots.txt, no debug routes, cross-site POSTs refused"
