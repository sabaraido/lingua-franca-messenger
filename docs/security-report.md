# LFM Server — Security Attention Report

**Date:** 2026-12-09
**Scope:** Go sources under `src/` (core, dispatch, dns, notification, passport, switchboard, web). Database / JSON file storage reviewed only for how the code handles it. Review was logical/static only — no runtime testing, no shell access.

## Summary

The codebase is generally solid: bcrypt password hashing, `crypto/rand` everywhere, constant-time comparisons, dummy-hash anti-enumeration measures, atomic 0600 temp-file saves, HTML-escaped SOAP output, and one-time token consumption. **No authentication bypass was found** — scope separation in `TokenStore`, ticket owner checks (`ConsumeFor`, `EqualFold(owner, pendingEmail/userEmail)`), pre-auth command whitelisting on NS, and single-use tokens all hold up logically.

However, there is a realistic **account-takeover chain** (plaintext secrets in logs + reusable 24h signed tickets + unencrypted TCP) plus several hardening gaps. Issues are listed by urgency.

---

## 🔴 Urgent

### 1. Bearer credentials logged in plaintext — log access = account takeover
Every server logs raw protocol lines:

- `src/servers/notification/server.go` — `[NS] << %s: %s` (every received line)
- `src/servers/switchboard/server.go` — `[SB] << ...`
- `src/servers/dispatch/server.go` — `[DS] << ...`

Those streams contain:

| Secret | Where it appears in logs | Impact |
|---|---|---|
| Passport tickets (`USR trID TWN S t=...&p=...`) | NS log | 5-minute login bearer token — hijack an in-progress sign-in |
| Signed SSO / Circle tickets (`USR ... SSO S t=...`) | NS log | **Reusable for 24h** (`SignedTicketTTL`, `src/servers/passport/rst.go`) — log reader can log in as that user and pull their full address book via ABCH until expiry |
| SB CKI keys / answer keys | NS + SB logs | Chat/session hijack |

The passport server carefully redacts tickets (`reTicketToken` in `src/servers/passport/server.go`) — but the NS/SB/DS raw-line logging defeats it.

**Fix:** Redact `t=...&p=...` patterns, CKI keys, and MD5 auth responses from all servers before logging. Consider a shared log-redaction helper in `core`.

### 2. Legacy MSNP7 MD5 auth is enabled by default
- `src/main.go`: `store.LegacyMD5 = getEnv("LFM_LEGACY_MD5", "on") != "off"` — on unless explicitly disabled.
- `src/core/legacyauth.go`: stores and accepts `md5(salt+password)` in users.json — a password-equivalent, fast-to-brute-force replay credential.
- Worse: `rememberLegacyMD5` **recreates** the MD5 value automatically after every successful bcrypt login, so even users who never touch MSNP7 clients accumulate weak credentials.

**Fix:** Default to off; purge existing `md5_salt`/`md5_hash` fields on load when disabled (the clearing logic in `setLegacyMD5Locked` only runs on user updates).

### 3. No rate limiting or lockout anywhere
All auth paths accept unlimited attempts:

- `login2.srf` and RST/RST2 — `src/servers/passport/server.go`, `rst.go`
- NS `USR MD5 / TWN / SSO` — `src/servers/notification/server.go`

The only defense is a dummy-bcrypt timing equalizer for unknown users (`userstore.go`). No per-IP throttle, no backoff → online brute force is trivially feasible.

Related: `verifyPassword` in `src/core/userstore.go` still accepts **unsalted SHA-256** legacy hashes. Upgrade-on-login helps, but until a user logs in they are one rainbow table from compromise.

---

## 🟠 High

### 4. Plaintext TCP by design; host networking deployment
Only the passport port has TLS in front (stunnel; hardcoded `127.0.0.1:8080` — good). DS/NS/SB (`:1863–1865`) and web (`:80`, all interfaces by default) speak raw MSNP with no encryption while tickets/keys flow over them (see #1 — sniffing = takeover). `docker-compose.yml` uses `network_mode: host`, and the DNS server binds to the public IP.

If this is strictly LAN-only it's a design choice; if reachable from anywhere, everything must be firewalled or tunneled.

### 5. Unbounded reads / no deadlines on DS, NS, SB → easy DoS
Only passport sets a read deadline (30s). The other three use `bufio.ReadString` in an open loop with:

- **No line-length cap** — one client can make the bufio buffer grow to GBs with a single giant "line"
- **No read/write deadlines** — slowloris-style goroutine/memory exhaustion
- **No per-IP connection limits**

**Fix:** `SetReadDeadline` on every connection, max-line guard, and a simple connection cap.

### 6. Passwords passed as CLI flags
`-adduser`, `-chpass`, `-setprofile` in `src/main.go`: passwords land in shell history and are visible to any local user via process listings (`ps`). Also a parsing bug with security impact: splitting on `:` means a password containing `:` is silently truncated/misaligned.

**Fix:** Read secrets from stdin prompts or environment variables instead of argv.

---

## 🟡 Medium

### 7. DNS server: open forwarder + intentional hijack target
`src/servers/dns/server.go`:

- With `LFM_DNS_UPSTREAM` set, any host that can reach UDP/53 gets forwarding — a classic open-resolver abuse vector (no rate limiting).
- By design it answers `passport.com`, `login.live.com`, `contacts.msn.com`, etc. with the server's IP: anyone who points at this DNS instead of yours gets full login MITM for free.

**Fix:** Firewall to known LAN clients; don't configure an upstream unless needed.

### 8. Web server logs request bodies from any path
`src/servers/web/server.go` `ServeHTTP` reads and logs up to 2KB of body for **every** request, including unhandled paths that just get a 404. On a host-network box, port 80 catches traffic meant for other services — their secrets end up in the mounted `./logs` volume. Raw client-controlled bytes also go into logs on all servers (control-character / log-forging risk).

### 9. Ticket key permissions checked only at creation
`src/core/tickets.go` `LoadSignedTickets` sets `0600` only when generating a new file; a pre-existing world-readable `ticket.key` is used as-is. This key forges all SSO/Circle/ABCH tickets.

**Fix:** Stat the existing file and fail (or chmod) if permissions are looser than 0600.

### 10. Client-controlled data relayed without validation
- `syncListVersion` (`src/servers/notification/server.go`) CAS-bumps the global list version to any client-supplied integer — unbounded but low impact.
- UUX personal messages and CHG `msnobj`/capabilities are stored and relayed verbatim to other clients (`server.go`, `lists.go`) — no format checks, so a malicious user can push arbitrary protocol-shaped payloads at peers' clients. Not server RCE, but it is the injection surface of the whole chat fabric.
- `handleADC` / `handleADD` accept any string containing `@` as an email (no length/format cap) — junk accumulates in contact lists and logs.

---

## Recommended fix order

1. **#1** — Redact secrets from logs (closes the log-leak takeover path).
2. **#2** — Flip `LFM_LEGACY_MD5` default to off + purge stored MD5 values on load.
3. **#3** — Add per-IP auth rate limiting on the passport server and NS USR handlers.
4. **#5** — Read deadlines + line-length caps (cheap DoS hardening).

These four close the takeover chain (log leak or sniff → session hijack) and the brute-force path with modest changes.

## Positives worth keeping

- bcrypt at default cost; hash upgrade-on-login for legacy formats
- `crypto/rand` for all tokens, salts, GUIDs, session keys
- Constant-time comparison (`subtle.ConstantTimeCompare`, `hmac.Equal`) on hashes and ticket signatures
- Dummy-hash verification to equalize timing for unknown users / non-existent MD5 data
- Atomic saves via temp file + rename, 0600 permissions
- HTML escaping of all user-controlled values in SOAP/XML responses
- One-time token consumption with scope separation (`TokenStore.Consume` deletes before validation)
- Pre-auth command whitelist on NS (only VER/INF/CVR/USR/PNG/OUT before login)