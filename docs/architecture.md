# LFM Architecture & Code Map

This document explains how the whole program fits together: which listeners run,
what state is shared between them, and where to look for each piece of behavior.

## English

### TL;DR

- **One Go process** (`src/main.go`) starts up to six listeners in goroutines:
  | Listener | Default | Package | Role |
  |---|---|---|---|
  | Dispatch Server (DS) | TCP `:1863` | [servers/dispatch](../src/servers/dispatch/server.go) | Version negotiation (`VER`/`CVR`) and redirect to NS via `XFR` |
  | Notification Server (NS) | TCP `:1864` | [servers/notification](../src/servers/notification/server.go) | Login, presence, contact lists — the heart of the server |
  | Switchboard Server (SB) | TCP `:1865` | [servers/switchboard](../src/servers/switchboard/server.go) | Chat session relay between users |
  | Passport | `127.0.0.1:8080` (plain HTTP, behind stunnel on `:443`) | [servers/passport](../src/servers/passport/server.go) | Emulates Microsoft Passport / Windows Live login (`login2.srf`, `RST.srf`, `RST2.srf`, ABCH address book) |
  | DNS | UDP `<LFM_PUBLIC_HOST>:53` | [servers/dns](../src/servers/dns/server.go) | Points all MSN-related domains at this server; optional upstream forwarding |
  | Web | TCP `:80` | [servers/web](../src/servers/web/server.go) | Client config (`MsgrConfig.asmx`) for 7.0/7.5 |

- **Three shared objects** connect everything (created in `main.go`):
  - `core.UserStore` — users, passwords, contacts and groups; persisted to a JSON file (`LFM_USERS_PATH`, default `/app/data/users.json`).
  - `core.TokenStore` — short-lived one-shot tokens passed between servers: Passport tickets, SB "CKI" keys, SB invite (RNG) keys. All in memory, all with TTLs.
  - `core.SignedTickets` — HMAC-signed reusable tickets for Windows Live Messenger, keyed by `data/ticket.key` next to the user file.

- **Login flow (MSN Messenger 5.0–7.5)**: client → DS (`VER`, `CVR`) → `XFR` redirect → NS;
  NS sends a Passport challenge (`USR trID TWN S ...`) → client logs into the Passport server through stunnel → Passport returns a ticket → client presents it to NS (`USR trID TWN S <ticket>`) → NS verifies via `TokenStore` → `completeLogin`.

- **Login flow (MSNP7, 3.x/4.x)**: no Passport. NS runs an MD5 challenge-response
  (`USR trID MD5 I/S`) against a stored `md5(salt+password)` value ([core/legacyauth.go](../src/core/legacyauth.go)).

- **Login flow (Windows Live Messenger / MSNP18)**: client fetches signed tickets from `RST2.srf`
  (`messengerclear.live.com` scope for NS `USR SSO S`, `contacts.msn.com` scope for the ABCH address book), then signs in to NS with a reusable signed ticket.

- **Protocol versions** are negotiated per connection and remembered on each session; nearly every
  handler branches on it (MSNP7 vs MSNP8/9 "list versions" vs MSNP10+ GUIDs vs MSNP11 nudges/UBX vs MSNP13+/18).

- **Cross-version chat**: SB relays `MSG` bodies unchanged, except that
  [core.AdaptMessage](../src/core/translate.go) rewrites datacast payloads (nudges/winks) into plain text for receivers whose client can't render them.

### Where to look

| I want to understand… | Read |
|---|---|
| Startup wiring, env vars, CLI flags (`-adduser`, `-chpass`, `-setprofile`, `-finduser`) | [src/main.go](../src/main.go) + this file's tables below |
| Users/passwords/contacts storage & hot-reload | [docs/core-package.md](core-package.md) → UserStore |
| Tokens/tickets/auth crypto details | [docs/core-package.md](core-package.md) → TokenStore / SignedTickets / legacyauth |
| Login, presence, contact lists (the biggest file) | [docs/notification-server.md](notification-server.md) |
| Chat relay, invites, nudges | [docs/switchboard-server.md](switchboard-server.md) |
| Redirect to NS | [docs/dispatch-server.md](dispatch-server.md) |
| Passport / RST.srf / RST2.srf / address book SOAP | [docs/passport-server.md](passport-server.md) |
| DNS trick & client config web endpoint | [docs/side-servers.md](side-servers.md) |
| Raw protocol captures | [docs/msnp8/README.md](msnp8/README.md) |

### Environment variables (all optional, read in `main.go`)

| Variable | Default | Meaning |
|---|---|---|
| `LFM_PUBLIC_HOST` | `127.0.0.1` | IP handed to clients in redirects and DNS answers |
| `LFM_DS_ADDR` / `LFM_NS_ADDR` / `LFM_SB_ADDR` | `:1863` / `:1864` / `:1865` | Listen addresses for DS/NS/SB |
| `LFM_USERS_PATH` | `/app/data/users.json` | User database file |
| `LFM_LEGACY_MD5` | `on` | Accept (and store) MSNP7 MD5 auth values; `off` disables and clears them |
| `LFM_DNS_ADDR` | `<LFM_PUBLIC_HOST>:53` | DNS listen address; `off` disables the built-in DNS server |
| `LFM_DNS_UPSTREAM` | *(unset)* | Forward non-MSN names here instead of NXDOMAIN-ing them |
| `LFM_DNS_EXTRA_ZONES` | *(unset)* | Extra comma-separated zones to point at LFM (e.g. `msn.com`) |
| `LFM_WEB_ADDR` | `:80` | Web server listen address; `off` disables it |

### TLS layout

The Passport listener speaks plain HTTP on localhost only. Clients are configured to trust a
self-signed CA (`scripts/gen-certs.sh`, files in `ca/`), and **stunnel** terminates SSLv2/SSLv3
on `:443` and forwards to `127.0.0.1:8080` — old clients require legacy TLS that modern OpenSSL
refuses, hence the dedicated base image ([Dockerfile.base](../Dockerfile.base), [stunnel.conf](../stunnel.conf)).

## 日本語

### TL;DR

- **単一のGoプロセス**(`src/main.go`)が、最大6つのリスナーをgoroutineで起動する:
  | リスナー | 既定値 | パッケージ | 役割 |
  |---|---|---|---|
  | Dispatch Server (DS) | TCP `:1863` | [servers/dispatch](../src/servers/dispatch/server.go) | バージョンネゴシエーション(`VER`/`CVR`)と `XFR` によるNSへのリダイレクト |
  | Notification Server (NS) | TCP `:1864` | [servers/notification](../src/servers/notification/server.go) | ログイン・在席通知・コンタクトリスト。サーバーの中核 |
  | Switchboard Server (SB) | TCP `:1865` | [servers/switchboard](../src/servers/switchboard/server.go) | ユーザー間のチャットセッションの中継 |
  | Passport | `127.0.0.1:8080`(平文HTTP。stunnel経由で`:443`) | [servers/passport](../src/servers/passport/server.go) | Microsoft Passport / Windows Live ログインの再現(`login2.srf`、`RST.srf`、`RST2.srf`、ABCHアドレス帳) |
  | DNS | UDP `<LFM_PUBLIC_HOST>:53` | [servers/dns](../src/servers/dns/server.go) | MSN関連ドメインをすべてこのサーバーへ向ける。上流転送はオプション |
  | Web | TCP `:80` | [servers/web](../src/servers/web/server.go) | 7.0/7.5向けのクライアント設定(`MsgrConfig.asmx`)配信 |

- **共有されるオブジェクトは3つ**(`main.go`で作成):
  - `core.UserStore` — ユーザー・パスワード・連絡先・グループ。JSONファイル(`LFM_USERS_PATH`、既定 `/app/data/users.json`)に永続化。
  - `core.TokenStore` — サーバー間で受け渡す短命な使い捨てトークン(Passportチケット、SBの"CKI"キー、SB招待(RNG)キー)。すべてメモリ上でTTL付き。
  - `core.SignedTickets` — Windows Live Messenger向けのHMAC署名済み・再利用可能なチケット。鍵はユーザーファイルと同じ場所の `data/ticket.key`。

- **ログインの流れ(MSN Messenger 5.0〜7.5)**: クライアント → DS(`VER`、`CVR`)→ `XFR`リダイレクト → NS。
  NSがPassportチャレンジ(`USR trID TWN S ...`)を送る → クライアントがstunnel経由でPassportsサーバーにログイン → Passportがチケットを返す → クライアントがそれをNSに提示(`USR trID TWN S <ticket>`)→ NSが `TokenStore` で照合 → `completeLogin`。

- **ログインの流れ(MSNP7、3.x/4.x)**: Passportは使わない。NSがMD5チャレンジレスポンス
  (`USR trID MD5 I/S`)で保存済みの `md5(salt+password)` と照合する([core/legacyauth.go](../src/core/legacyauth.go))。

- **ログインの流れ(Windows Live Messenger / MSNP18)**: クライアントが `RST2.srf` から署名付きチケットを受け取る
  (NSの `USR SSO S` 用は `messengerclear.live.com` スコープ、ABCHアドレス帳用は `contacts.msn.com` スコープ)。その後、再利用可能な署名済みチケットでNSにサインインする。

- **プロトコルバージョン**は接続ごとにネゴシエーションされセッションに保持される。ほぼすべてのハンドラがこれに分岐する
  (MSNP7 と MSNP8/9 の「リスト版数」形式と MSNP10以降のGUID、MSNP11のナッジ/UBX、MSNP13+/18)。

- **バージョンをまたぐチャット**: SBは `MSG` ボディをそのまま中継するが、
  [core.AdaptMessage](../src/core/translate.go) が受信側クライアントが扱えない datacast(ナッジ・ウインク)をプレーンテキストに書き換える。

### 参照先

| 知りたいこと | 読む場所 |
|---|---|
| 起動時の配線、環境変数、CLIフラグ(`-adduser`、`-chpass`、`-setprofile`、`-finduser`) | [src/main.go](../src/main.go) + 以下の表 |
| ユーザー/パスワード/連絡先の保存とホットリロード | [docs/core-package.md](core-package.md) → UserStore |
| トークン/チケット・認証の暗号詳細 | [docs/core-package.md](core-package.md) → TokenStore / SignedTickets / legacyauth |
| ログイン・在席通知・コンタクトリスト(一番大きいファイル) | [docs/notification-server.md](notification-server.md) |
| チャット中継・招待・ナッジ | [docs/switchboard-server.md](switchboard-server.md) |
| NSへのリダイレクト | [docs/dispatch-server.md](dispatch-server.md) |
| Passport / RST.srf / RST2.srf / アドレス帳SOAP | [docs/passport-server.md](passport-server.md) |
| DNSの仕組みとクライアント設定Webエンドポイント | [docs/side-servers.md](side-servers.md) |
| 実機の通信キャプチャ | [docs/msnp8/README.md](msnp8/README.md) |

### 環境変数(すべて省略可。`main.go`で読まれる)

| 変数 | 既定値 | 意味 |
|---|---|---|
| `LFM_PUBLIC_HOST` | `127.0.0.1` | リダイレクトやDNS応答でクライアントに渡すIPアドレス |
| `LFM_DS_ADDR` / `LFM_NS_ADDR` / `LFM_SB_ADDR` | `:1863` / `:1864` / `:1865` | DS/NS/SBのリッスンアドレス |
| `LFM_USERS_PATH` | `/app/data/users.json` | ユーザーデータベースのファイルパス |
| `LFM_LEGACY_MD5` | `on` | MSNP7のMD5認証を受け付け(保存もする)。`off` で無効化し値を消去 |
| `LFM_DNS_ADDR` | `<LFM_PUBLIC_HOST>:53` | DNSのリッスンアドレス。`off` で内蔵DNSサーバーを無効化 |
| `LFM_DNS_UPSTREAM` | *(未設定)* | MSN以外の名前をこの先へ転送する(未設定ならNXDOMAINを返す) |
| `LFM_DNS_EXTRA_ZONES` | *(未設定)* | LFMへ向けるドメインの追加(カンマ区切り。例: `msn.com`) |
| `LFM_WEB_ADDR` | `:80` | Webサーバーのリッスンアドレス。`off` で無効化 |

### TLSの構成

Passportリスナーはローカルホスト上の平文HTTPで話すだけ。クライアントには自己署名CA(`scripts/gen-certs.sh`、ファイルは `ca/`)を信頼させるよう設定し、**stunnel** が
`:443` で SSLv2/SSLv3 を終端して `127.0.0.1:8080` へ転送する。古いクライアントはレガシーTLSを要求するため、
最新のOpenSSLでは使えない — これが専用ベースイメージ([Dockerfile.base](../Dockerfile.base)、[stunnel.conf](../stunnel.conf))の理由である。