# Deploying tickit

tickit runs as one static binary and one SQLite file on the shared host, behind its Caddy, at https://tickit.zweiundeins.gmbh. The unit and the site are both `tickit`. This page covers the first install, a private instance, staff accounts, deploys and rollbacks, backups and restores, and the monitoring. lith's guides [Deploying](https://lith.zweiundeins.gmbh/docs/guides/deploying), [Metrics and monitoring](https://lith.zweiundeins.gmbh/docs/guides/monitoring) and [Backups](https://lith.zweiundeins.gmbh/docs/guides/backups) explain the design these files come from.

## Where things live

| On the host | From | What it is |
| --- | --- | --- |
| `/opt/tickit/tickit` | `go tool task build` | the binary, root-owned; `tickit.prev` beside it is the rollback target |
| `/var/lib/tickit/tickit.db` | the unit's `StateDirectory` | the database (with `-wal` and `-shm`), owned by `tickit`, mode 0600 |
| `/var/lib/tickit/backups/` | `tickit-backup.timer` | the daily copies, the newest 30 |
| `/var/lib/tickit/backups/pre-deploy/` | `tickit-deploy` | the copies taken before a deploy that migrates, the newest 10 |
| `/var/lib/tickit/.tickit.db-litestream/`, `tmp/` | Litestream, with a bucket | the WAL segments on their way to the replica; the daily test restore |
| `/etc/tickit/tickit.env` | `deploy/tickit.env.example` | optional settings, root-owned, mode 0600 |
| `/etc/systemd/system/tickit.service` | `deploy/tickit.service` | the unit |
| `/etc/systemd/system/tickit-metrics.socket` | `deploy/tickit-metrics.socket` | the metrics' listener on `127.0.0.1:7205`, which systemd holds and passes to the unit |
| `/run/tickit/tickit.sock` | the unit's `RuntimeDirectory` | the socket Caddy proxies to, mode 0660 in a directory of mode 0750, group `tickit` |
| `/etc/systemd/system/tickit-backup.{service,timer}` | `deploy/` | the daily backup |
| `/etc/systemd/system/tickit.service.d/replica.conf` | `deploy/tickit-replica.conf` | with a bucket only: the S3 network, `TMPDIR`, a longer stop |
| `/usr/local/bin/tickit-deploy` | `deploy/tickit-deploy` | deploy and rollback |
| `/etc/caddy/sites/tickit.caddy` | `deploy/tickit.caddy` | the site block |
| `/var/log/caddy/tickit-access.log` | Caddy | the access log, JSON, mode 0640, kept 30 days |
| `/etc/prometheus/apps/tickit.yml` | `deploy/observability/tickit.metrics.yml` | the metrics target, `{app="tickit", slot="prod"}` |
| `/etc/prometheus/targets/tickit.yml` | `deploy/observability/tickit.targets.yml` | the blackbox probes |
| `/etc/alloy/tickit.alloy` | `deploy/observability/tickit.alloy` | the journal and the access log, to Loki |
| `/etc/grafana/provisioning/alerting/rules-tickit.yaml` | `deploy/observability/rules-tickit.yaml` | tickit's alert rules |

The process listens on the Unix socket `/run/tickit/tickit.sock` for Caddy, whose user is in the group `tickit` (`setup-host.sh` adds it), and serves `/metrics` on `127.0.0.1:7205` for Prometheus, a listener that `tickit-metrics.socket` opens and systemd passes in. The unit may reach no address in either direction, loopback included (`IPAddressDeny=any`, no `IPAddressAllow`), and may bind no port: so a stolen deploy key, which runs any binary as `tickit`, cannot reach Caddy's admin API or the host's other services on loopback. tickit sends no mail and connects nowhere, unless a bucket is set for [Offsite replication](#offsite-replication), whose drop-in allows the S3 endpoint's network and systemd-resolved's stub. A connection to the metrics port starts a stopped `tickit` again, so whatever stops it to touch the database stops the socket too: `systemctl stop tickit-metrics.socket tickit`.

## First install

As root on the host, with the binary from `go tool task build` and a copy of `deploy/` in the current directory. On libretto this ran on 2026-10-20 (see [The cut-over of 2026-10-20](#the-cut-over-of-2026-10-20)); a new host starts at [Units, settings and the first deploy](#units-settings-and-the-first-deploy).

### The user

The unit runs as the system user `tickit`, with its home in the state directory:

```sh
id tickit || useradd --system --home /var/lib/tickit --shell /usr/sbin/nologin tickit
usermod -d /var/lib/tickit tickit
install -d -m 0755 -o root -g root /opt/tickit
```

### Units, settings and the first deploy

```sh
install -m 0644 tickit.service tickit-metrics.socket tickit-backup.service tickit-backup.timer /etc/systemd/system/
install -d -m 0700 -o root -g root /etc/tickit
install -m 0600 -o root -g root tickit.env.example /etc/tickit/tickit.env
${EDITOR:-vi} /etc/tickit/tickit.env   # TICKIT_DEMO=1 for the public demo, else TICKIT_OPERATOR
install -m 0755 tickit-deploy /usr/local/bin/
systemctl daemon-reload
systemctl enable tickit.service
systemctl enable --now tickit-metrics.socket tickit-backup.timer
tickit-deploy ./tickit
```

systemd reads the env file as root before it starts the process, so mode 0600 root:root is enough. The env file decides the mode (DM-12): `TICKIT_DEMO=1` runs the public demo, as libretto does; without it, `TICKIT_OPERATOR` names who runs the instance and how to reach them, and every page needs a login. With neither, `tickit serve` refuses to start. `tickit-deploy` creates the database on the first start and runs the migrations. Until the binary is in place, `systemd-analyze verify` reports `/opt/tickit/tickit is not executable`; that is expected. Without `--now` the timer stays inactive until the next boot, and `systemctl list-timers tickit-backup.timer` lists nothing.

### The Caddy block

DNS: `tickit.zweiundeins.gmbh` has an A record pointing at the host (179.237.86.212). Caddy asks for the certificate when it loads the block, so on another host the records come first.

```sh
usermod -aG tickit caddy    # or setup-host.sh, below
install -m 0644 tickit.caddy /etc/caddy/sites/
runuser -u caddy -- env HOME=/var/lib/caddy caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
systemctl restart caddy     # a restart, once, for the new group; later changes take a reload
```

`caddy validate` runs as the caddy user: run as root, it creates the access log owned by root and the next reload fails. The block only proxies: tickit compresses and serves everything itself and sets its own security headers, so the block has no `encode` and no file handlers.

The access log keeps no secret. Its filter hashes the tab id (`/stream?tab=`, `/pace?tab=`) and the one-time image upload URL's token (`/api/v1/images/uploads?token=`, FR-151.16) in the address, deletes the signals a `@get` sends in its `datastar` parameter, the `Tab-Id`, `Page-Path` and `Referer` headers and the response's `Location`; Caddy leaves `Authorization` and `Cookie` out by itself. tickit's own log names a request's path without its query. A new route that takes a secret in its address needs a `hash` line in that filter.

### Monitoring drop-ins

```sh
bash setup-host.sh
```

`setup-host.sh` installs the four files in `observability/` where the host's Prometheus, Alloy and Grafana load them, each only if that service is installed. It reloads Alloy and puts the old file back if Alloy refuses the new one, reloads Grafana's alert rules through its admin API (or says to restart Grafana when it has no admin password), and never restarts tickit or Caddy. It adds Caddy's user to the group `tickit`, which the socket needs (Caddy takes a new group at its next restart, not at a reload). It also removes the old `/etc/systemd/system/tickit.service.d/listen.conf` once the new unit is installed, since the unit itself keeps tickit on loopback. Run it again after changing a file in `observability/`.

### The demo content and the admin account

With `TICKIT_DEMO=1`, the server seeds a new, empty database at its first start and marks it as a demo's (DM-13.2); it refuses to start on a database with content that is not a demo's. Without the demo nothing is seeded. Create the site admin either way:

```sh
(umask 077; tr -dc A-Za-z0-9 </dev/urandom | head -c 32 > /etc/tickit/admin-password)
runuser -u tickit -- /opt/tickit/tickit account create -db /var/lib/tickit/tickit.db \
	-email admin@zweiundeins.gmbh -username admin -name 'Site Admin' -role admin < /etc/tickit/admin-password
```

The seed takes about 0.3 s on libretto. Without the demo, that admin creates every further account on `/admin`, each with a first password the person changes at their first login (DM-14.4, FR-141). `/etc/tickit/admin-password` is root:root, mode 0600, and the only copy of the admin's password.

### A restore, once

Take a copy and restore it as [Restoring a copy](#restoring-a-copy) describes, then check that the site answers (NFR-70, acceptance 12.11). The procedure is then known to work on this host before anybody depends on it.

The drill can run beside production without touching it: a copy of the newest daily copy in a scratch directory, served by the release binary as an unprivileged user on a free loopback port, without metrics. As root on the host:

```sh
ls -la /var/lib/tickit/backups/                       # the newest tickit-<UTC time>.db
D=$(mktemp -d /tmp/tickit-drill.XXXXXX)
install -o nobody -g nogroup -m 0600 /var/lib/tickit/backups/tickit-20261020T181927Z.db $D/tickit.db
chown nobody:nogroup $D && chmod 0700 $D
sqlite3 -readonly $D/tickit.db 'PRAGMA integrity_check'                  # ok
runuser -u nobody -- /opt/tickit/tickit migrations-pending -db $D/tickit.db
sqlite3 -readonly $D/tickit.db 'SELECT username, site_role, status FROM accounts'
sqlite3 -readonly $D/tickit.db 'SELECT count(*) FROM moderation_log'
ss -ltn 'sport = :7199'                                # the port is free
runuser -u nobody -- /opt/tickit/tickit serve -db $D/tickit.db -addr 127.0.0.1:7199 -metrics '' &
curl -sS http://127.0.0.1:7199/healthz
curl -sS -w ' %{http_code}\n' http://127.0.0.1:7199/readyz
for u in / /projects /login /WEB-1; do curl -sS -o /dev/null -w "$u %{http_code}\n" http://127.0.0.1:7199$u; done
sleep 60; curl -sS http://127.0.0.1:7199/healthz; curl -sS -w ' %{http_code}\n' http://127.0.0.1:7199/readyz
kill -TERM $(pgrep -f "tickit serve -db $D/tickit.db")
rm -rf $D
```

`nobody` cannot read `/var/lib/tickit`, so the server sees the copy and nothing else. On libretto on 2026-10-20 at 21:08 UTC, with the binary `c277aad`, from `tickit-20261020T181927Z.db` (2.8 MB, the only daily copy then):

- The copy passed `integrity_check`. `migrations-pending` printed 1 (the copy was at schema 72, the binary brings 73), and `serve` applied it at the start: afterwards the copy was at 73 and `migrations-pending` printed 0.
- `/healthz` answered `ok c277aad` 113 ms after the start. `/readyz` answered 503 `not ready: static` while the static files were compressed, and 200 from about 1.1 s on; after the minute both still answered.
- `/` (200, 128 KB), `/projects` (200), `/login` (200) and `/WEB-1` (200, "WEB-1 One-page checkout") rendered from the copy, with its 139 issues and 988 events.
- The staff account was there: `admin`, site role admin, active. The moderation log had 0 rows (nothing had been moderated yet), the security log 1, `demo_resets` 0 (no nightly reset had run yet).
- The server logged a warning that no `GOMEMLIMIT` was set (the unit sets one; the drill runs outside it), stopped within 2 s of SIGTERM, and the scratch directory was deleted. Production answered `ok c277aad` throughout.

So a restore of a real copy brings back the staff accounts and the moderation log (NFR-72); the seed brings back the demo content as [A lost database](#a-lost-database) says.

### Deploys from CI

`setup-host.sh` with the public half of a deploy key also creates the user `tickit-deploy`, whose key may run `sudo -n /usr/local/bin/tickit-deploy -` and nothing else:

```sh
ssh-keygen -t ed25519 -N "" -C "ci@tickit" -f tickit-deploy-key   # on your machine
bash setup-host.sh tickit-deploy-key.pub                           # on the host, as root
```

A job then deploys with `ssh tickit-deploy@<host> < tickit`. lith's `site/deploy/README.md` shows a GitHub workflow that does this, with the key as an environment secret. Deleting `/var/lib/tickit-deploy/.ssh/authorized_keys` takes the access away.

## A private instance

The same binary runs a team's real projects without the demo's parts (DM-12, DM-14): no guests, no seed, no nightly reset, every page behind a login, and with `-api` the JSON API and `/mcp` for scripts and LLM agents acting for an account (FR-151, FR-153, FR-154). It runs anywhere but the public demo's host, whose data is public and whose people include strangers; for confidential data, on a host reached only through a VPN.

The files in `deploy/` assume one instance per host, named `tickit`, on `/run/tickit/tickit.sock` with metrics on `127.0.0.1:7205`, so a private instance on its own host takes the steps of [First install](#first-install) unchanged, with three edits:

- `/etc/tickit/tickit.env`: no `TICKIT_DEMO`, and
  ```sh
  TICKIT_OPERATOR=Example AG, it@example.com   # who runs it, on the login and privacy pages
  TICKIT_LIMITS=private                        # a page's private sizes (PI-18)
  TICKIT_API=1                                 # /api/v1/, /mcp and the tokens on /account
  TICKIT_BASE_URL=https://tickit.example.com   # the URL people open, for the links in API and MCP answers
  ```
- `/etc/caddy/sites/tickit.caddy`: the instance's host name in place of `tickit.zweiundeins.gmbh`. Behind a VPN, either let Caddy listen on the VPN's address only (`bind`), or answer other clients with a 403 (`@outside not remote_ip 10.0.0.0/8` and `respond @outside 403`).
- `observability/tickit.targets.yml`: the instance's URLs for the probes. In `observability/rules-tickit.yaml`, leave out the rules `tickit-reset-failed` and `tickit-reset-missing`: nothing resets, so the second would fire after 26 hours.

To install tickit as an app (FR-160) a browser needs a secure context: the service worker, the offline page and the install prompt work over HTTPS only, or on `localhost` and `127.0.0.1`. The public demo has it through Caddy. A private instance reached over plain HTTP, such as a VPN address, works as a page but does not install: put TLS in front, with Caddy and a certificate for its host name, or with Tailscale's HTTPS in front of Caddy (`tailscale serve` gives it a `*.ts.net` name with a certificate; the unit listens on its socket, not on a port). Keep `-secure` on, which the unit passes, so the cookie and HSTS match. On a phone, Chrome offers "Install app" in its menu and Safari "Add to Home Screen" in its share sheet.

`security-smoke.sh` and the curl after a deploy take the instance's URL and `private`; against a URL it checks only what a visitor gets, the login page among it, while on a binary it also logs in with an account of its own and asks the debug paths again. The first admin comes from `tickit account create` as in [The demo content and the admin account](#the-demo-content-and-the-admin-account); `-role moderator` is refused, since the role grants nothing without the demo. That admin creates every further account on `/admin` (DM-14.4, FR-141).

### API tokens and an MCP client

A person creates a token on `/account` (read, or read and write; 30, 90 or 365 days or no expiry; at most 10), and the page shows it once. It acts with that person's rights and nothing else. With the token in an environment variable rather than on the command line:

```sh
export TICKIT_TOKEN=tk_...
curl -fsS -H "Authorization: Bearer $TICKIT_TOKEN" https://tickit.example.com/api/v1/projects
curl -fsS -H "Authorization: Bearer $TICKIT_TOKEN" 'https://tickit.example.com/api/v1/issues?q=checkout&assignee=me'
curl -fsS -H "Authorization: Bearer $TICKIT_TOKEN" -H 'Content-Type: application/json' -H 'Idempotency-Key: plan-step-1' \
  -d '{"project":"WEB","type":"task","summary":"Write the import","priority":"high","assignee":"me","due":"2027-01-15","estimate":4}' \
  https://tickit.example.com/api/v1/issues
curl -fsS https://tickit.example.com/api/v1/openapi.json   # every route, parameter, body and answer
```

The `type` is `epic`, `story`, `task`, `bug` or `subtask` (a subtask needs a `parent`), the priority `low`, `medium`, `high` or `critical`, both in any case; the estimate is in hours. The same `Idempotency-Key` sent again answers the issue it created and creates no second one.

Claude Code connects to the MCP endpoint with:

```sh
claude mcp add --transport http tickit https://tickit.example.com/mcp --header "Authorization: Bearer $TICKIT_TOKEN"
```

Write tools answer the URL of the issue, project or page they changed. Without `-base-url` (`TICKIT_BASE_URL`) its host is the one the client called, which a person's browser may not reach: a session that calls `http://172.17.0.1:7106/mcp` would get links to `172.17.0.1`. Set it to the URL people open, with a path if the proxy serves tickit under one; `serve` refuses a value that is not an absolute `http` or `https` URL, or holds a query or fragment, at startup (FR-151.15). It also becomes the server of `/api/v1/openapi.json`, and an `Origin` header must name it.

Its tools (`whoami`, `search_issues`, `get_issue`, `create_issue`, `append_to_page` and the rest) call the same functions as the API's routes, with the same rights and limits; a read-only token lists only the read tools. A revoked or expired token answers 401 at its next call. A site admin revokes all of an account's tokens on `/admin`.

### Instructions for the instance's agents

Every MCP client receives the server's instructions when it connects. `-mcp-instructions` (`TICKIT_MCP_INSTRUCTIONS`) appends a Markdown file of the instance's own under the heading "This instance" (FR-157.6): which project a session works in, what the statuses mean, which refs scripts keep. `serve` reads it at start and stops when the file is missing, over 8 KB, not UTF-8, or set without `-api`; a change takes a restart.

```sh
TICKIT_MCP_INSTRUCTIONS=/etc/tickit/mcp.md
```

An example for Claude sessions that keep their open points in tickit:

```markdown
Every repository has its project: find it with list_projects and repo set to the repository's path. Create none; ask when there is none.

- An open point at the end of your work (unpushed commits, a failing test, a cleanup) is an issue of type task in that project.
- A question for Ada goes to the status "Waiting for Ada", with the question in a comment.
- A deadline is the issue's due date.
- A finding a script keeps (ops-check) goes through upsert_issue with the ref ops-check:<package>; move it to Done once the check is clean.
- HANDOFF.md and PROGRESS.md become issues with the refs plan/HANDOFF.md and plan/PROGRESS.md.
```

A project made through the API takes its workflow and repository in one call:

```sh
curl -fsS -H "Authorization: Bearer $TICKIT_TOKEN" -H 'Content-Type: application/json' \
  -d '{"key":"WEB","name":"Website","repo":"/develop/web","statuses":[{"name":"To Do","category":"todo"},{"name":"In Progress","category":"inprogress"},{"name":"Waiting for Ada","category":"inprogress","attention":true},{"name":"Done","category":"done"}]}' \
  https://tickit.example.com/api/v1/projects
curl -fsS -X PUT -H "Authorization: Bearer $TICKIT_TOKEN" -H 'Content-Type: application/json' \
  -d '{"type":"task","summary":"nats-server 2.10 is out of date","reopen":true}' \
  https://tickit.example.com/api/v1/projects/WEB/issues/by-ref/ops-check:nats-server   # 201 creates, 200 updates
curl -fsS -H "Authorization: Bearer $TICKIT_TOKEN" \
  'https://tickit.example.com/api/v1/issues?due_to=2027-01-31&category=todo&category=inprogress&sort=due&dir=asc'
```

Sessions keep a work log in the wiki: a space such as `LOG`, one page per project titled like the project, to which `append_to_page` with `space`, `title` and `create: true` adds an entry under the session's own heading, creating the page the first time (FR-158).

## Staff accounts

Visitors need no account. Staff accounts (moderators and admins) are made on the host, as the `tickit` user, with the password on standard input so it appears in no process list and no shell history:

```sh
read -rsp 'Password: ' pw; echo
printf '%s\n' "$pw" | runuser -u tickit -- /opt/tickit/tickit account create \
	-db /var/lib/tickit/tickit.db -email ada@example.com -username ada -name 'Ada Admin' -role admin
unset pw
```

`TICKIT_PASSWORD` in the environment works too, and wins over standard input. The password has 8 to 128 characters; `-role` is `none`, `moderator` or `admin`, and `moderator` is refused on a database that is not a demo's, where the role grants nothing (DM-12.5). Always run it as `tickit`: run as root, it would leave root-owned `-wal` and `-shm` files that the server cannot open. It works while the server runs. A `-db` that does not exist is refused (the server's first start makes it), unless `-create` asks for a new one. Staff accounts survive the nightly reset.

## Deploying

A new release, from a clean checkout of the commit to ship, on your machine:

```sh
go tool task build                          # ./tickit: CGO_ENABLED=0, -trimpath, the version from git describe
ssh libretto sudo tickit-deploy - < tickit  # or, on the host: tickit-deploy ./tickit
curl -fsS https://tickit.zweiundeins.gmbh/healthz
bash deploy/security-smoke.sh https://tickit.zweiundeins.gmbh demo
```

The second argument is the mode the host should run, `demo` or `private`: the script fails when the site answers in the other (DM-12.8).

CI deploys the same way as the restricted user: `ssh tickit-deploy@<host> < tickit` ([Deploys from CI](#deploys-from-ci)). A dirty tree builds a version ending in `-dirty`, which `/healthz` then reports.

`tickit-deploy`:

1. checks that the file is an ELF binary and runs `--version` as `tickit`, without network, for ten seconds at most;
2. runs the new binary's `migrations-pending` on the database. If the binary refuses the database (its schema is newer than the binary's newest migration), the script stops and nothing changes. If the binary would apply migrations, the script first takes a copy with `tickit backup` into `/var/lib/tickit/backups/pre-deploy` (NFR-71), and stops if the copy fails;
3. keeps the running binary aside, moves the new one in place and restarts `tickit`;
4. waits up to 30 seconds for `/healthz` on `/run/tickit/tickit.sock` to answer `ok <new version>` (on `http://127.0.0.1:7105` while a unit from before the socket runs);
5. if it does not, puts the old binary back. If the new binary migrated the database and the old one refuses it, the script stops `tickit` and `tickit-metrics.socket`, moves the migrated database to `tickit.db.failed-<time>` and puts the copy from step 2 in its place, then starts the old binary. If the old binary refuses a database that was migrated before the deploy, as after `tickit demo mark`, there is no copy from step 2, and the script says to restore one by hand.

On a restart every open page reconnects: the streams end with `sse.Reconnect`, and the pages open them again on the new process (NFR-42). The unit's `TimeoutStopSec=30` covers the drain: the streams end at once, requests get ten seconds and still reach the writer, then the writer commits its queue.

Migrations run when the binary opens the database (NFR-65). `tickit migrations-pending -db /var/lib/tickit/tickit.db` prints how many the binary would apply.

### The release that brings `-demo`, once

The release that brings the flag (DM-12.2, DM-13.4) runs only with `TICKIT_DEMO=1` in the env file and on a database marked as a demo's. libretto's database holds the demo's content from before the mark existed, so `serve -demo` refuses it, and `tickit-deploy` alone would put the old binary back. v0.6.3 has no `tickit demo mark`, so the new binary marks the database from a staging path before the deploy, with the server stopped. As root on the host, with the new `./tickit` and a copy of `deploy/` in the current directory:

```sh
systemctl stop tickit-metrics.socket tickit
runuser -u tickit -- /opt/tickit/tickit backup -db /var/lib/tickit/tickit.db \
	-backups /var/lib/tickit/backups/pre-deploy -keep 10            # the copy, taken by the old binary
ls -t /var/lib/tickit/backups/pre-deploy/ | head -n 1               # note its name
install -m 0755 ./tickit /opt/tickit/tickit.mark
runuser -u tickit -- /opt/tickit/tickit.mark demo mark -db /var/lib/tickit/tickit.db   # migrates, then marks
rm /opt/tickit/tickit.mark
grep -qx TICKIT_DEMO=1 /etc/tickit/tickit.env || printf '\nTICKIT_DEMO=1\n' >> /etc/tickit/tickit.env
tickit-deploy ./tickit                                              # nothing left to migrate, so no second copy
curl -fsS https://tickit.zweiundeins.gmbh/healthz
bash deploy/security-smoke.sh https://tickit.zweiundeins.gmbh demo
```

`demo mark` applies the release's migrations as it opens the database, so from then on the old binary refuses it. Going back after the mark therefore needs the copy from the second step: stop `tickit` and its socket (`systemctl stop tickit-metrics.socket tickit`), restore that copy as [Restoring a copy](#restoring-a-copy) says without starting `tickit`, then `tickit-deploy rollback`. v0.6.3 ignores `TICKIT_DEMO`, so the env file can stay. What was written since the mark is lost. If `tickit-deploy` itself fails after the mark, it puts the old binary back, which refuses the migrated database, and says to restore a copy: restore it the same way, then `systemctl start tickit` in place of the rollback.

`tickit demo mark` writes itself to the security log; `tickit demo unmark` takes the mark off, after which no seed, reset or "Reset now" touches the database.

The sequence was rehearsed on 2026-12-18 on a development machine, with the host's paths in a scratch directory and the unit's command line run by hand in place of systemd: a database seeded by v0.6.3 (139 issues, 42 pages, 1,150 events, an admin, schema 93), started and stopped once, then these steps with the new binary. `demo mark` applied 3 migrations and set the mark, `tickit-deploy`'s check found 0 pending, `serve` with the env file started with `mode=demo demo_db=true`, the counts were unchanged at schema 97, and `security-smoke.sh ... demo` passed against it. v0.6.3 refused the migrated database and served the copy again once it was restored.

### The move to the sockets, once

Until this release the unit served Caddy on `127.0.0.1:7105`, opened its metrics port itself and could reach everything on the host's loopback, Caddy's admin API included. The release after v0.9.6 serves Caddy on `/run/tickit/tickit.sock`, takes the metrics' listener from `tickit-metrics.socket` and reaches no address (lith v0.6.4). The new binary goes first, on the old unit: it opens its own ports when systemd passes none. Then the units, then Caddy. As root on libretto, with the new `./tickit` and a copy of `deploy/` in the current directory:

```sh
install -m 0755 tickit-deploy /usr/local/bin/      # asks the socket once it is there, the port before
tickit-deploy ./tickit                             # the new binary, still on 127.0.0.1:7105
bash setup-host.sh                                 # Caddy's user joins the group tickit
ls /etc/systemd/system/tickit.service.d/           # replica.conf there? then also: install -m 0644 tickit-replica.conf /etc/systemd/system/tickit.service.d/replica.conf
install -m 0644 tickit.service tickit-metrics.socket /etc/systemd/system/
systemctl daemon-reload
systemctl stop tickit                              # frees 7205 for the socket; the site is down from here
systemctl enable --now tickit-metrics.socket
systemctl start tickit                             # now on /run/tickit/tickit.sock
install -m 0644 tickit.caddy /etc/caddy/sites/
runuser -u caddy -- env HOME=/var/lib/caddy caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
systemctl restart caddy                            # a restart, for the new group; the site is back
```

Then check:

```sh
journalctl -u tickit -n 20 | grep serving          # addr=unix:/run/tickit/tickit.sock metrics=127.0.0.1:7205
curl -fsS --unix-socket /run/tickit/tickit.sock http://localhost/healthz
curl -fsS https://tickit.zweiundeins.gmbh/healthz
curl -s http://127.0.0.1:7205/metrics | grep ^tickit_build_info
ss -ltnp 'sport = :7205'                           # held by systemd
ss -ltn 'sport = :7105'                            # nothing
systemctl show tickit -p IPAddressDeny -p IPAddressAllow -p SocketBindDeny
bash deploy/security-smoke.sh https://tickit.zweiundeins.gmbh demo
```

The site is down from the stop until Caddy's restart, a few seconds when the commands run in one go; the restart of Caddy also ends the other sites' open connections on the host. Going back: install the old `tickit.service` and `tickit.caddy`, `systemctl daemon-reload`, `systemctl disable --now tickit-metrics.socket`, `systemctl restart tickit`, `systemctl reload caddy`.

## Rolling back

```sh
tickit-deploy rollback
```

returns to the binary that ran before the last good deploy, with the same checks and health wait. Across a deploy that migrated, the previous binary refuses the database, and `rollback` says so and changes nothing. Going back past a migration takes the copy from before it, and loses what was written since:

```sh
ls /var/lib/tickit/backups/pre-deploy/       # the copy from before the migrating deploy
systemctl stop tickit-metrics.socket tickit  # else the next scrape starts it again
# then the steps of "Restoring a copy" with that copy, but without starting tickit
tickit-deploy rollback
```

## Backups

`tickit-backup.timer` runs `tickit backup` every day at 03:30 Europe/Zurich, half an hour before the nightly reset. It writes a consistent copy with `VACUUM INTO` while the server runs, checks it with `PRAGMA integrity_check`, and keeps the newest 30 in `/var/lib/tickit/backups` (NFR-70). A copy that fails the check stays as `tickit-<time>.db.bad`, no older copy is deleted, and the unit fails, which `systemctl list-units --failed` and the journal show:

```sh
systemctl list-timers tickit-backup.timer
journalctl -u tickit-backup.service -n 20
```

The copies sit on the host's disk. Copy `/var/lib/tickit/backups` off the machine as well (restic, rsync) to survive a lost disk.

### Restoring a copy

```sh
systemctl stop tickit-metrics.socket tickit  # else the next scrape starts it again
cd /var/lib/tickit
ls backups/                                   # pick a copy: tickit-<UTC time>.db
runuser -u tickit -- /opt/tickit/tickit migrations-pending -db backups/tickit-20261021T013000Z.db
runuser -u tickit -- sh -c 'mkdir -p aside && mv tickit.db tickit.db-wal tickit.db-shm aside/ 2>/dev/null; cp -T backups/tickit-20261021T013000Z.db tickit.db && chmod 0600 tickit.db'
systemctl start tickit                       # brings the socket back
curl -fsS --unix-socket /run/tickit/tickit.sock http://localhost/readyz
```

Every step in the state directory runs as tickit, so root never follows a link the service could have left there. `migrations-pending` opens the copy read-only: it prints a number for a copy the binary can run on (and migrates at the start), and fails for one that is not a database or is newer than the binary. Delete `aside/` once the restored database has served for a while. With replication on, leave `.tickit.db-litestream` where it is: the start uploads the copy as a full image, and the replica keeps its older history.

### A lost database

With the database lost, the latest copy brings back the staff accounts and the moderation log, and the seed brings back the demo content (NFR-72): restore the copy as above, log in as an admin and use "Reset now", or wait for the reset at 04:00. With replication on, the server restores the database from the replica by itself when the file is missing at its start, also on a new host with the env file, the drop-in and an empty `/var/lib/tickit`.

## Offsite replication

The daily copies die with the host's disk. With `TICKIT_BACKUP_BUCKET` set, the server replicates the database with Litestream, embedded through lith's `backup` module, to S3-compatible storage (NFR-73): every commit reaches the bucket within seconds, under `<prefix>/tickit/` (`TICKIT_BACKUP_PREFIX`, default `tickit`), and a restore reaches any moment of the last 30 days (`-backup-retention`). Without a bucket nothing replicates, the server logs `no replication: a lost disk loses the database` at start, and `tickit_backup_enabled` is 0. The flags are in [Settings](#settings); the defaults suit Infomaniak's native S3 in Geneva (`https://s3.gva2.infomaniak.cloud`, region `gva2`, path style), and there is no default bucket.

- At start the server restores the database from the replica when the file is missing, before it opens it, and logs `backup: restored the database from its replica`.
- Every hour it prunes history older than the retention window; it takes a snapshot a day.
- Every day, the first time ten minutes after the start, it restores the replica into `/var/lib/tickit/tmp`, runs `PRAGMA integrity_check`, and logs `backup: restore verified` or `backup: restore verification failed`. A replica that still fails 30 minutes, 2 hours and 6 hours later is one line at ERROR per day, `backup: the replica does not restore`: alert on that line in Loki. Lith's metrics `tickit_backup_*` show the last sync, the last verification and the WAL segments waiting on the disk.
- A stop drains the writer, then gives the replica its final sync; the drop-in allows 45 s for it (`TimeoutStopSec`).
- Only one process may replicate the database. `account create`, `seed` and `demo mark|unmark` read the same `TICKIT_BACKUP_*` settings: with them they restore a missing file first, leave the checkpoints to Litestream and attach nothing, and the server uploads what they wrote, at once while it runs or at its next start. Run them with the env file, as below. Without it they open the database as without replication, which is safe while the server is stopped; its next start then uploads the whole database once.
- The demo's nightly reset is ordinary commits: one transaction that deletes the visitors' content and bumps the epoch, then the seed's commands. Litestream ships them like any other write, so the replica follows the demo through its reset, and a restore to a moment before 04:00 brings back that day's content. `tickit seed -force` and "Reset now" are the same. The public demo needs no replica, since a copy and the seed bring it back (NFR-72); replication is for a private instance.

### The bucket and its keys

The key on the server can delete what it wrote. So that a stolen server or key cannot take the history with it, the bucket keeps every version, and only a second key, kept off the server, reads them back:

1. Create the bucket with Object Lock on. It can only be turned on when the bucket is created, and it turns on versioning. Give it a default retention of at least the replica's retention, 30 days, in compliance mode (no key can shorten it) or governance mode (a key with `s3:BypassGovernanceRetention` can). Every version then stays at least that long after its upload, also once Litestream has pruned it. Where the provider has no Object Lock, turn on versioning and give no key `s3:DeleteObjectVersion`.
2. Add two lifecycle rules: noncurrent versions expire some days after the lock's retention ends (35 days for a lock of 30), so the bucket does not grow without end, and `AbortIncompleteMultipartUpload` after 1 day for cut-off uploads. On S3 over OpenStack Swift, test that they exist first.
3. The server's key may use this bucket and nothing else: `s3:ListBucket`, `s3:GetObject`, `s3:PutObject`, `s3:DeleteObject`, `s3:ListBucketMultipartUploads` and `s3:AbortMultipartUpload`. It may not destroy versions or change the bucket: no `s3:DeleteObjectVersion`, `s3:PutBucketVersioning`, `s3:PutLifecycleConfiguration`, `s3:PutBucketObjectLockConfiguration`, `s3:PutBucketPolicy` or `s3:BypassGovernanceRetention`. A delete by this key only adds a delete marker. Its id and secret go into `/etc/tickit/tickit.env`, or the secret into a root-only file for `TICKIT_BACKUP_SECRET_FILE`. Where the provider cannot limit a key to these actions, compliance mode is what protects the versions.
4. A second key may only list and read versions: `s3:ListBucket`, `s3:ListBucketVersions`, `s3:GetObject` and `s3:GetObjectVersion`. It lives in the password manager, never on the server, and runs `tickit restore -as-of`.

`TICKIT_BACKUP_CONTENT_MD5` (on by default) sends the Content-MD5 header that a bucket with Object Lock wants on every upload. An upload of 5 MiB or more goes up in parts without it, which a provider that wants a checksum on each part refuses: watch the log of the first start, which uploads the whole database.

### Turning it on

As root on the host, with a copy of `deploy/` in the current directory:

```sh
install -d -m 0755 /etc/systemd/system/tickit.service.d
install -m 0644 tickit-replica.conf /etc/systemd/system/tickit.service.d/replica.conf
${EDITOR:-vi} /etc/tickit/tickit.env   # TICKIT_BACKUP_BUCKET, TICKIT_BACKUP_ACCESS_KEY_ID, TICKIT_BACKUP_SECRET_ACCESS_KEY
systemctl daemon-reload
systemctl restart tickit
journalctl -u tickit -n 30 | grep -E 'serving|backup'               # serving ... replicated=true
curl -s http://127.0.0.1:7205/metrics | grep -E '^tickit_backup_(enabled|attached)' # 1, and 1 once the first sync is done
```

The drop-in lets the unit reach Infomaniak's S3 network (`83.166.128.0/19`; another provider needs its own addresses) and systemd-resolved's stub on `127.0.0.53` and `127.0.0.54`, and nothing else on loopback. On a host whose `/etc/resolv.conf` names a resolver elsewhere (`grep nameserver /etc/resolv.conf`), put its address in the drop-in's commented `IPAddressAllow=`, or the bucket's name never resolves and the replica never attaches. The drop-in also puts the daily test restore on disk in `/var/lib/tickit/tmp` instead of the unit's private `/tmp`, and gives the stop 45 s. The first start uploads the whole database beside the server, which listens at once: `tickit_backup_attached` is 0 until the database is in the bucket. A replica that refuses (a rotated key, no route) does not stop the server either; it logs `backup: attach failed` at ERROR and tries again, after 10 s and then up to every 5 minutes, and the WAL grows until it attaches.

The commands that write the database then run with the unit's settings, as the `tickit` user, while the server runs or is stopped:

```sh
systemd-run --wait --pipe --collect --uid=tickit --gid=tickit \
	-p StateDirectory=tickit -p EnvironmentFile=/etc/tickit/tickit.env \
	/opt/tickit/tickit demo mark -db /var/lib/tickit/tickit.db
```

`account create` takes the same prefix, with the password on standard input, which `--pipe` passes on.

### A restore drill with -as-of

Once after turning replication on, and again after a change to the bucket or its keys, restore with the read-only key on a machine other than the server, then serve the result as in [A restore, once](#a-restore-once). With the release binary as `./tickit`:

```sh
D=$(mktemp -d)
export TICKIT_BACKUP_BUCKET=tickit-backup                        # the bucket's name
read -rp 'Reader key id: ' TICKIT_BACKUP_ACCESS_KEY_ID; export TICKIT_BACKUP_ACCESS_KEY_ID
read -rsp 'Reader secret: ' TICKIT_BACKUP_SECRET_ACCESS_KEY; echo; export TICKIT_BACKUP_SECRET_ACCESS_KEY
./tickit restore -db $D/latest.db                                 # the latest state
./tickit restore -db $D/then.db -as-of "$(date -u -d '-1 hour' +%Y-%m-%dT%H:%M:%SZ)"
./tickit restore -db $D/then.db                                   # refused: the file exists
sqlite3 -readonly $D/then.db 'PRAGMA integrity_check'             # ok
sqlite3 -readonly $D/latest.db 'SELECT max(position) FROM lith_events'
sqlite3 -readonly $D/then.db 'SELECT max(position) FROM lith_events'   # smaller, if anything was written in the hour
unset TICKIT_BACKUP_BUCKET TICKIT_BACKUP_ACCESS_KEY_ID TICKIT_BACKUP_SECRET_ACCESS_KEY   # the drill's server replicates nothing
./tickit serve -db $D/then.db -addr 127.0.0.1:7199 -metrics '' -operator drill &
curl -sS http://127.0.0.1:7199/healthz
kill %1; rm -rf $D
```

`restore` writes into a path where no database is and refuses one that exists. `-as-of` (RFC 3339, UTC) reads the bucket as it was just before that second, from its object versions and delete markers, so what was deleted, overwritten or added since does not count; it writes nothing to the bucket. `restore` checks the file with `PRAGMA integrity_check` and renames one that fails to `.bad`. Write down the date, the binary, both times and the counts here; the drill has not run against a real bucket yet (NFR-73.8).

After a stolen key, take the first second of the attack from the bucket's `LastModified` times, not the server's clock (`aws s3api list-object-versions --bucket <bucket> --prefix tickit/tickit/` with the read-only key lists the versions and delete markers). Restore `-as-of` that second into a new file, stop `tickit`, move `tickit.db`, `tickit.db-wal`, `tickit.db-shm` and `.tickit.db-litestream` aside, install the restored file as in [Restoring a copy](#restoring-a-copy), give the server a new key and a new `TICKIT_BACKUP_PREFIX`, since the old prefix holds the attacker's writes, and start it. Stop it with `systemctl stop tickit-metrics.socket tickit`, or the next scrape starts it again while its files move. The start uploads the database under the new prefix.

### A replica that does not restore

When the database file is missing at the start and the replica holds WAL segments but no full image they start from, the restore fails, and so does the start. A new database in its place would replace what is left of the replica. `serve`, `account create`, `seed` and `demo mark|unmark` then stop with `tickit.db is missing and the replica does not restore it, so tickit does not start with an empty database in its place`, followed by lith's reason, `the replica holds WAL segments but no full image they start from`, and systemd starts the unit again every second until the file is back. The failed starts write nothing to the bucket. Then:

1. Stop the unit and its socket: `systemctl stop tickit-metrics.socket tickit`.
2. Restore the replica as it was before its full images went, with the read-only key and `tickit restore -as-of` as in [A restore drill with -as-of](#a-restore-drill-with--as-of). The bucket's versions keep the deleted images for the retention period.
3. If that restore fails as well, take the latest daily copy instead.
4. Install the file as [Restoring a copy](#restoring-a-copy) says, with a new `TICKIT_BACKUP_PREFIX` if you do not trust the old one, and start `tickit`. The start uploads the database as a full image.

To give the old replica up and start empty on purpose, set a new `TICKIT_BACKUP_PREFIX`; there is no flag that starts empty on a replica that still holds data.

The first start with backup v0.3.12 or later uploads the whole database once. tickit attaches in the background, so `/healthz` answers during that upload and `tickit-deploy`'s `HEALTH_TIMEOUT` of 30 s needs no change. A restore at the start, as on a new host, happens before tickit listens: if `tickit-deploy` runs that start, raise `HEALTH_TIMEOUT` for it, or a large database makes it time out and go back.

## The nightly reset

The demo resets every night at 04:00 Europe/Zurich (DM-03). The app schedules it itself, so the host needs no timer or cron job for it. Ten minutes before, every open page says "The demo resets in 10 minutes. Your changes will be deleted."; while it runs, actions answer 503 and pages say "The demo is resetting". It deletes every visitor's issues, pages, comments, notifications, tab state, events and guests, keeps the staff accounts with their logins, the display preferences of every session, the security log, the moderation log and the blocks, then writes the seed again. It takes well under a second (`benchmarks/RESULTS.md`). The reset counts itself in `tickit_resets_total{outcome}`, both outcomes from 0 on, which the alert rules read, and its duration in `tickit_reset_seconds`; a failed reset is logged at ERROR with its cause, and the admin page's Demo tab lists the last resets.

A site admin resets by hand with "Reset now" on `/admin/demo`. `serve -demo` seeds an empty database at startup, and `tickit seed -db data/tickit.db` seeds a new one (`-force` empties one first, as the reset does, and keeps its staff accounts). Only a database marked as a demo's is seeded over or reset (DM-13): the seed marks the database it seeds, `tickit demo mark` and `unmark` change the mark of a stopped server's database, and a reset, "Reset now" and `tickit seed -force` refuse a database without it. A development database from before the mark needs `tickit demo mark -db data/tickit.db` once.

## The cut-over of 2026-10-20

The old demo (Go with an embedded NATS, `/opt/tickit/bin/web` on `*:7105`, five SQLite files in `/opt/tickit/data`) served `tickitdemo.zweiundeins.gmbh` until 2026-10-20. The rewrite imports nothing of it (acceptance 12.13, Q4). On libretto:

1. `systemctl stop tickit` and `systemctl disable tickit`. Its embedded NATS ran inside the same process (a random port, 34221), so stopping the unit ended it; the host's `nats.service` belongs to php-via and stays.
2. One archive, root:root, mode 0600: `/var/backups/tickit-old-2026-10-20.delete-after-2026-11-19.tar.zst`, with a README beside it. It holds `/opt/tickit` (data, NATS store, binaries, source), `/etc/tickit/env`, the old unit and its `listen.conf`, `tickitdemo.caddy`, `/etc/prometheus/targets/tickitdemo.yml`, `/etc/alloy/tickitdemo.alloy` and the old access logs. Both files were deleted on 2026-11-19.
3. Removed: `/etc/alloy/tickitdemo.alloy` (then `alloy validate /etc/alloy` and Alloy's reload), `/etc/prometheus/targets/tickitdemo.yml`, `/opt/tickit`, `/etc/tickit/env`, `/var/log/caddy/tickitdemo-access*.log*` and `/var/log/caddy/tickit.log`; `setup-host.sh` removed `tickit.service.d/listen.conf`.
4. The steps of [First install](#first-install), then `tickitdemo.caddy` out and `tickit.caddy` in before one `caddy validate` and `systemctl reload caddy`.

`tickitdemo.zweiundeins.gmbh` has no site block since: its DNS record still points at the host, and Caddy ends the TLS handshake with an internal error.

## Metrics, probes, logs and alerts

- **Metrics:** Prometheus's `apps` job scrapes `127.0.0.1:7205`, which `tickit-metrics.socket` holds, as `{app="tickit", slot="prod"}`. The host's Grafana dashboard "lith apps" shows tickit under the namespace `tickit`. `deploy/observability/tickit.metrics.yml` lists the metrics: lith's writer, live hub, stream budget and event store (`tickit_writer_*`, `tickit_live_*`, `tickit_sse_budget_*`, `tickit_events_*`), tickit's own counters (`tickit_rate_limited_total`, `tickit_refusals_total`, `tickit_logins_total`, `tickit_edit_batches_total`, `tickit_page_editors_max`, `tickit_moderation_actions_total`, `tickit_resets_total{outcome}`, `tickit_reset_seconds`, `tickit_guests_active`, `tickit_tick_seconds`, `tickit_folded_events_total`, `tickit_fold_seconds`), `tickit_build_info{version}`, `go_*` and `process_*`.
- **Probes:** the blackbox exporter fetches `https://tickit.zweiundeins.gmbh/` with `http_2xx` and `/healthz` with `http_2xx_ok` (a 200 whose body starts with `ok `), labelled `service: tickit`.
- **Health:** `/healthz` answers `ok <version>` while the process serves; `/readyz` answers 200 while the read pool answers and the writer, the hub and the event runner run, else 503 naming the failing check (NFR-75). Neither goes through the request log.
- **Logs:** tickit logs slog's text format to the journal, at Info and above. Alloy ships it to Loki as `{job="tickit", level="..."}`, and the access log as `{job="caddy", site="tickit"}` through the host's `caddy_logs` pipeline. Loki and Caddy keep 30 days (NFR-28); the journal is a size-capped buffer. lith logs a view's key and a stream's id with each run of 20 or more letters, digits, `-` and `_` that holds a digit or a capital (session and tab ids, but also an issue's or page's id) as the first 8 hex digits of its SHA-256, the digits Caddy's `hash` filter writes for a tab id: search for `printf %s <id> | sha256sum | cut -c1-8`, never for the id itself.
- **Alerts:** `rules-tickit.yaml` fires when more than 1% of requests answer a 5xx for 5 minutes (from the access log, with at least 5 errors), when a reset fails (`tickit_resets_total{outcome="failed"}` rises), and when no reset succeeds for 26 hours. The host's rules cover the rest of NFR-78: a failed probe ("External endpoint unreachable"), tick overruns and a parked projector (`rules-lith-apps.yaml`), and a unit that fails or keeps restarting (`rules-services.yaml`). Checked on 2026-10-20 at 21:09 UTC through Grafana's read-only rules API (`GET http://127.0.0.1:3000/api/prometheus/grafana/api/v1/rules` with the admin credentials of `/etc/grafana/grafana.env`): the group `tickit` holds its three rules, each evaluated every 60 s with health ok, state inactive and its one instance Normal, and the host rules named above evaluate with health ok as well (NFR-78).

To check the metrics by hand: `curl -s http://127.0.0.1:7205/metrics | grep ^tickit_`.

## Settings

Every flag can also come from the environment as `TICKIT_<FLAG>`, upper case with `-` as `_`: `-session-ttl` is `TICKIT_SESSION_TTL`. A flag on the command line wins over the environment. On the host the unit's command line sets `-addr`, `-db`, `-secure` and `-streams`, and systemd passes the metrics' listener; the rest can go into `/etc/tickit/tickit.env`. No flag is a secret, and none has a default that would be one (NFR-05): the S3 secret key of offsite replication comes from `TICKIT_BACKUP_SECRET_ACCESS_KEY` or the file of `-backup-secret-file` only.

`tickit serve` (the default command):

| Flag | Variable | Default | On the host | What it does |
| --- | --- | --- | --- | --- |
| `-addr` | `TICKIT_ADDR` | `127.0.0.1:7105` | `unix:/run/tickit/tickit.sock` | listen on host:port, or on a Unix socket as `unix:/path` (mode 0660) |
| `-metrics` | `TICKIT_METRICS` | `127.0.0.1:7205` | none: `tickit-metrics.socket` | Prometheus metrics on this loopback host:port; empty for none; a non-loopback address is refused. A socket systemd passes as `metrics` goes first |
| `-db` | `TICKIT_DB` | `data/tickit.db` | `/var/lib/tickit/tickit.db` | the SQLite database |
| `-synchronous` | `TICKIT_SYNCHRONOUS` | `NORMAL` | `NORMAL` | `NORMAL` (a power loss can undo up to about 35 s of commits) or `FULL` (one fsync per batch, loses none) |
| `-streams` | `TICKIT_STREAMS` | `200` | `200` | how many streams may be open at once; more get 503, which the page retries. Change it with the unit's memory settings |
| `-session-ttl` | `TICKIT_SESSION_TTL` | `24h` | `24h` | how long a login lasts |
| `-secure` | `TICKIT_SECURE` | `false` | `true` | served over HTTPS: a `__Host-` cookie and HSTS |
| `-demo` | `TICKIT_DEMO` | `false` | `true` on libretto | the public demo: guests, the seed of an empty database, the nightly reset and "Reset now", moderation, reports, the word list, the caps, the demo notice and its privacy page (DM-12); without it every page needs a login (DM-14). It refuses a database with content that is not a demo's (DM-13.2) |
| `-operator` | `TICKIT_OPERATOR` | none | none on libretto | who runs the instance and how to reach them, which the login and privacy pages show; required without `-demo` |
| `-api` | `TICKIT_API` | `false` | `false` on libretto | the JSON API under `/api/v1/`, `/mcp` and the personal tokens on `/account` (FR-151, FR-153, FR-154); refused with `-demo` |
| `-base-url` | `TICKIT_BASE_URL` | none | none on libretto | the site's public URL, `http` or `https`, maybe with a path, which the URLs of MCP answers and the OpenAPI document's server start with (FR-151.15); refused at start when it is not one. Without it, the request's host |
| `-mcp-instructions` | `TICKIT_MCP_INSTRUCTIONS` | none | none on libretto | a Markdown file of at most 8 KB that the MCP server's instructions end with, under "This instance" (FR-157.6); needs `-api` |
| `-limits` | `TICKIT_LIMITS` | `demo` | `demo` on libretto | a page's size limits: `demo` (200 KB, 2,000 blocks) or `private` (1 MB, 10,000 blocks; PI-18), apart from `-demo` |
| `-dev` | `TICKIT_DEV` | `false` | `false` | development: static files as written, not minified; the mode comes from `-demo` or `-operator` as without it |
| `-debug` | `TICKIT_DEBUG` | `false` | `false` | log at debug level |
| `-backup-bucket` | `TICKIT_BACKUP_BUCKET` | none | none on libretto | replicate the database with Litestream to this S3 bucket ([Offsite replication](#offsite-replication)); without it (and `-backup-dir`) nothing replicates |
| `-backup-endpoint` | `TICKIT_BACKUP_ENDPOINT` | `https://s3.gva2.infomaniak.cloud` | | the S3 endpoint; empty for AWS |
| `-backup-region` | `TICKIT_BACKUP_REGION` | `gva2` | | the S3 region |
| `-backup-prefix` | `TICKIT_BACKUP_PREFIX` | `tickit` | | the key prefix of the replica in the bucket |
| `-backup-access-key-id` | `TICKIT_BACKUP_ACCESS_KEY_ID` | none | | the key that writes the replica; with its secret only |
| (none) | `TICKIT_BACKUP_SECRET_ACCESS_KEY` | none | | its secret, never a flag |
| `-backup-secret-file` | `TICKIT_BACKUP_SECRET_FILE` | none | | a file that holds the secret, in place of the variable |
| `-backup-force-path-style` | `TICKIT_BACKUP_FORCE_PATH_STYLE` | `true` | | the bucket in the URL's path, as S3 other than AWS mostly needs |
| `-backup-content-md5` | `TICKIT_BACKUP_CONTENT_MD5` | `true` | | Content-MD5 on every upload, which Object Lock wants |
| `-backup-retention` | `TICKIT_BACKUP_RETENTION` | `720h` | | how far back a restore reaches; the bucket's lock must keep versions at least as long |
| `-backup-snapshot-interval` | `TICKIT_BACKUP_SNAPSHOT_INTERVAL` | `24h` | | the time between two snapshots |
| `-backup-dir` | `TICKIT_BACKUP_DIR` | none | | replicate to a directory instead of S3: a mounted volume, tests |

`account create`, `seed` and `demo mark|unmark` take the same `-backup-*` flags (see [Offsite replication](#offsite-replication)).

`tickit restore` writes the replica into a new file, with the `-backup-*` flags above and:

| Flag | Variable | Default | What it does |
| --- | --- | --- | --- |
| `-db` | `TICKIT_DB` | `data/tickit.db` | where to write the database; it must not exist |
| `-as-of` | `TICKIT_AS_OF` | none | read the bucket as it was just before this time, RFC 3339 such as `2026-12-22T04:10:00Z`, from its object versions, with a key that may read them |

`tickit backup`:

| Flag | Variable | Default | On the host | What it does |
| --- | --- | --- | --- | --- |
| `-db` | `TICKIT_DB` | `data/tickit.db` | `/var/lib/tickit/tickit.db` | the database to copy |
| `-backups` | `TICKIT_BACKUPS` | `data/backups` | `/var/lib/tickit/backups` | the directory of the copies |
| `-keep` | `TICKIT_KEEP` | `30` | `30` | how many copies to keep |

`tickit account create`:

| Flag | Variable | Default | What it does |
| --- | --- | --- | --- |
| `-db` | `TICKIT_DB` | `data/tickit.db` | the database |
| `-email` | `TICKIT_EMAIL` | none | the account's email address |
| `-username` | `TICKIT_USERNAME` | none | 2 to 50 letters, digits, `.`, `-` or `_` |
| `-name` | `TICKIT_NAME` | the username | the full name shown beside what the account does |
| `-role` | `TICKIT_ROLE` | `none` | the site role: `none`, `moderator` (a demo's database only) or `admin` |
| `-create` | `TICKIT_CREATE` | `false` | make the database when `-db` is missing (with `-backup-*`, restored from the replica); without it a missing `-db` is an error, so a typo makes no database of its own |
| (none) | `TICKIT_PASSWORD` | standard input | the password, 8 to 128 characters; never a flag |

`tickit migrations-pending` takes `-db` (`TICKIT_DB`, default `data/tickit.db`) and prints how many migrations the binary would apply to it. `tickit --version` prints `tickit <version>`, the version from `git describe` that the build stamps into `main.version`.

The unit also sets `GOMEMLIMIT=448MiB`, beside `MemoryHigh=512M` and `MemoryMax=640M`. The live hub gives the streams half of `GOMEMLIMIT` for their encoders and frames, which holds 200 streams once the budget moves them to smaller windows; change the three and `-streams` together. At NFR-38's load (200 streams, 20 editors, a database of 1,000,000 events) the process held up to 519 MiB of anonymous memory besides the database pages it maps, a little above `MemoryHigh`, where systemd starts to reclaim and throttle (benchmarks/RESULTS.md, Capacity); `GOMEMLIMIT=400MiB` or `MemoryHigh=576M` would leave room. `go tool task dev` serves the demo on `127.0.0.1:8080` with `-dev -demo` and without metrics, `go tool task dev-private` a private instance with `-api` from `data/private.db`.

## Checking a build locally

`go tool task smoke` builds the binary as CI does (`CGO_ENABLED=0`, `-trimpath`, the version from `git describe`) and runs `deploy/smoke-test.sh` on it: `--version`, `/healthz`, `/readyz`, the home page with HSTS under `-secure`, `/metrics` on its own port and not on the public one, `migrations-pending`, `backup`, and an exit within 30 seconds of SIGTERM. `go tool task vuln` runs govulncheck, which CI runs on every push and which fails on a vulnerability in code the binary calls.
