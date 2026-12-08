# Passport Server

Emulates the Microsoft Passport / Windows Live login stack on `127.0.0.1:8080` as plain HTTP,
reached by clients through stunnel (SSLv2/SSLv3 termination on `:443`). Files: [server.go](../src/servers/passport/server.go) (routing), [rst.go](../src/servers/passport/rst.go) (WS-Trust RST.srf), [rst2.go](../src/servers/passport/rst2.go) (RST2 envelope variants), [abch.go](../src/servers/passport/abch.go) (address book SOAP).

## English

### TL;DR

- **Routing** (`handleConn`): reads one HTTP request per connection, then dispatches by path:
  | Path | Handler | Purpose |
  |---|---|---|
  | `/rdr/pprdr.asp` | `handleNexus` | Nexus discovery: replies with a fixed `PassportURLs:` header pointing at login/register/privacy URLs — this is how clients find `login2.srf`. |
  | `/login2.srf` | `handleLogin` | Basic-style Passport auth (`Authorization: Passport1.4 ... sign-in=... pwd=...`). Success → 200 with an `Authentication-Info` header carrying a one-shot ticket; failure → 401 `da-status=failed`. The password never gets logged (only the email). |
  | `/RST.srf`, `/RST2.srf` (POST) | `handleRST` | SOAP WS-Trust token requests from 7.5 / WLM. See below. |
  | `/abservice/...` (POST, with matching SOAPAction) | `handleABCH` | Address book calls for WLM. See [abch.go](../src/servers/passport/abch.go). |
  | anything else | — | Logged as "unhandled" (with any `<TicketToken>` values redacted from the body) and answered 404 — useful for discovering what new clients want. |

- **RST.srf** ([rst.go](../src/servers/passport/rst.go)): parses `Username`/`Password` out of the XML with regexes, authenticates against UserStore, then issues one token per requested service address:
  | Requested address | Token returned | Type |
  |---|---|---|
  | `http://passport.net/tb` | dummy encrypted blob (clients don't decrypt it) | legacy |
  | `messenger.msn.com` (7.5 sign-in) | fresh random ticket → `TokenStore`, scope `"passport"`, 5-min TTL | one-shot |
  | `messengerclear.live.com` (WLM NS sign-in) | **signed reusable** ticket, scope `"messengerclear"`, 24h + a proof key (`RequestedProofToken`) | signed |
  | `contacts.msn.com` (address book) | **signed reusable** ticket, scope `"contacts"`, 24h | signed |
  | any other address | random dummy token (format-compatible, unused) | one-shot |

- **RST2.srf** ([rst2.go](../src/servers/passport/rst2.go)): same logic as RST but a different envelope the WLM client actually accepts — SOAP 1.2 / WS-Trust 2005/02 namespaces, `wsa:Action`/timestamp headers, account block (PUID + CID derived deterministically from SHA-256 of the email in `accountIDs`), and attached/unattached token references per token. Wrong envelope shape ⇒ client silently drops the connection at NS.

- **ABCH address book** ([abch.go](../src/servers/passport/abch.go)): WLM keeps contacts in SOAP, not in NS. Every call must carry a valid `contacts` ticket in `<TicketToken>`; LFM then serves UserStore contents directly:
  - `FindMembership` → Allow/Block/Reverse membership lists mapped from AL/BL/RL contact memberships (plus an empty Pending role).
  - `ABFindContactsPaged` → all FL contacts + groups, a synthetic "Me" entry whose annotations carry GTC and BLP privacy settings, and a base64-wrapped **CircleTicket** (scope `"circle"`) that the client later sends back in NS's `USR SHA A`.
  - Known limitation: adding/removing WLM contacts is not implemented; `ADL/RML` from NS are accepted but not applied.

- Fault responses use Microsoft-style SOAP fault headers (`psf:authstate` etc.) so clients show a normal "wrong password" error instead of a protocol breakdown.

## 日本語

### TL;DR

- **ルーティング**(`handleConn`): 接続ごとにHTTPリクエストを1つ読んで、パスで振り分ける:
  | パス | ハンドラ | 目的 |
  |---|---|---|
  | `/rdr/pprdr.asp` | `handleNexus` | Nexus発見: 固定の `PassportURLs:` ヘッダーを返し、login/register/privacy のURLを教える。クライアントが `login2.srf` を見つける経路。 |
  | `/login2.srf` | `handleLogin` | Basic形式のPassport認証(`Authorization: Passport1.4 ... sign-in=... pwd=...`)。成功 → 使い捨てチケット入りの `Authentication-Info` ヘッダー付き200、失敗 → 401 `da-status=failed`。パスワードはログに出さない(メールのみ)。 |
  | `/RST.srf`、`/RST2.srf`(POST) | `handleRST` | 7.5 / WLMからのSOAP WS-Trustトークン要求。下記参照。 |
  | `/abservice/...`(POST、対応するSOAPAction付き) | `handleABCH` | WLMのアドレス帳呼び出し。[abch.go](../src/servers/passport/abch.go) 参照。 |
  | それ以外 | — | 「未処理」として記録(`<TicketToken>` の値はボディから伏せる)し404を返す — 新しいクライアントが何を取りに来るか調査できる。 |

- **RST.srf**([rst.go](../src/servers/passport/rst.go)): 正規表現でXMLから `Username`/`Password` を抜き出し、UserStoreで認証してから、要求されたサービスアドレスごとに1つトークンを発行する:
  | 要求されるアドレス | 返すトークン | 種類 |
  |---|---|---|
  | `http://passport.net/tb` | ダミーの暗号化ブロブ(クライアントは復号しない) | legacy |
  | `messenger.msn.com`(7.5のサインイン) | 新規ランダムチケット → `TokenStore`、スコープ `"passport"`、TTL 5分 | 使い捨て |
  | `messengerclear.live.com`(WLMのNSサインイン) | **署名済み・再利用可能**なチケット、スコープ `"messengerclear"`、24時間 + 鍵(`RequestedProofToken`)付き | 署名付き |
  | `contacts.msn.com`(アドレス帳) | **署名済み・再利用可能**なチケット、スコープ `"contacts"`、24時間 | 署名付き |
  | その他のアドレス | ランダムなダミー(形式は互換、使われない) | 使い捨て |

- **RST2.srf**([rst2.go](../src/servers/passport/rst2.go)): ロジックはRSTと同じだが、WLMクライアントが実際に受け付ける別のエンベロープ — SOAP 1.2 / WS-Trust 2005/02 の名前空間、`wsa:Action`/タイムスタンプヘッダー、メールアドレスのSHA-256から決定的に導かれるアカウント情報(PUID + CID、`accountIDs`)、トークンごとの attached/unattached 参照。この形でないとクライアントはトークンを読まずにNS接続を切る。

- **ABCHアドレス帳**([abch.go](../src/servers/passport/abch.go)): WLMは連絡先をNSではなくSOAPで持つ。どの呼び出しにも `<TicketToken>` に有効な `contacts` チケットが必要。認証後はUserStoreの内容をそのまま返す:
  - `FindMembership` → AL/BL/RL の所属から Allow/Block/Reverse メンバーシップリストを生成(Pending は空)。
  - `ABFindContactsPaged` → FL連絡先とグループすべて、GTCとBLPプライバシー設定を注釈に持つ合成の「Me」エントリ、そしてクライアントが後にNSの `USR SHA A` で送り返す base64包み **CircleTicket**(スコープ `"circle"`)。
  - 既知の制限: WLMからの連絡先追加/削除は未実装。NSへの `ADL/RML` も受理するだけで反映しない。

- フォールト応答はMicrosoft風のSOAPフォールトヘッダー(`psf:authstate` など)を使い、プロトコル崩壊ではなく普通の「パスワード違い」エラーとしてクライアントに出る。