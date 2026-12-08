# The `core` Package

Shared building blocks used by every server. No code here talks to the network — it's all data,
crypto and policy helpers.

## English

### TL;DR

| File | What it is | Used by |
|---|---|---|
| [userstore.go](../src/core/userstore.go) | JSON-file user database: accounts, passwords, contacts (FL/AL/BL/RL lists), privacy mode | all servers via NS/SB/Passport; also the `lfm -adduser`-style CLI in `main.go` |
| [groups.go](../src/core/groups.go) | Contact group CRUD on top of UserStore (numeric ID for MSNP8/9, GUID for MSNP10+) | notification server list commands |
| [tokens.go](../src/core/tokens.go) | In-memory one-shot tokens with scope + TTL (`TokenStore`) | Passport tickets → NS; SB CKI keys → SB; RNG invite keys → SB |
| [tickets.go](../src/core/tickets.go) | Reusable HMAC-SHA256-signed tickets for Windows Live Messenger (`SignedTickets`, `data/ticket.key`) | passport (issue), notification + passport/ABCH (verify) |
| [legacyauth.go](../src/core/legacyauth.go) | MSNP7 MD5 challenge-response auth values (`md5(salt+password)`), stored per user | notification server; populated on password changes & successful modern logins |
| [protocols.go](../src/core/protocols.go) | `SupportedProtocols` map, `NegotiateProtocol`, `CVRClientVersion` | dispatch + notification servers |
| [translate.go](../src/core/translate.go) | `ClientInfo` (protocol generation of a logged-in user) and `AdaptMessage` (rewrite datacasts for old clients) | switchboard server relay path |
| [event.go](../src/core/event.go), [eventbus.go](../src/core/eventbus.go) | "Lingua Franca" common event model (`InternalEvent`, `EventType`, `Capability`, `EventBus`) — **scaffolding, currently unused by the servers** (SB relays directly instead). Kept for a planned adapter-based design. | nobody yet |

### UserStore details

- Backed by one JSON file (a list of users). Emails are keys and lowercased internally (`normalizeEmail`).
- **Hot reload**: before every read/write it `stat`s the file; if mtime or size changed since last load (e.g. `lfm -adduser` ran in another process) it re-reads from disk. Saves go to `<path>.tmp` then rename, so readers never see a half-written file.
- **Passwords**: bcrypt (`$2...`). Legacy SHA-256 hashes are accepted and transparently upgraded on the next successful sign-in ([verifyPassword](../src/core/userstore.go)). Unknown users still run a dummy bcrypt compare to keep response time constant (user enumeration defense), same trick in `ChangePassword`/`SetProfile`.
- **Contacts**: each has an email, friendly name, GUID, a list of membership bits (`FL`, `AL`, `BL`, `RL`) and optional group memberships. Group value `"default"` (`DefaultGroup`) means MSNP8/9's implicit group 0 ("Other Contacts"); empty groups means the same thing.
- `Get()` deliberately returns only email/friendly name/privacy — never hashes.

### TokenStore details

Three scopes exist (constants in [tokens.go](../src/core/tokens.go)):

| Scope | Issued by | Verified by | Meaning |
|---|---|---|---|
| `"passport"` | Passport server on login success | NS `USR ... TWN S` / one-shot tickets from RST.srf | The compact Passport ticket (`t=...&p=`) |
| `"sb-usr"` | NS `XFR SB` (2 min TTL) | SB `USR trID email cki` | Lets a user open a chat session on SB |
| `"sb-ans:<sessionID>"` | SB `CAL` (2 min TTL, per invitee) | SB `ANS trID email key <session>` | Invite/answer key for one specific conversation |

`Consume()` deletes the token regardless of the outcome — tokens are strictly single-use and scope-checked, so a stolen CKI can't be replayed at ANS. Expired entries are pruned lazily on every `Put`.

### SignedTickets details

- Format: `t=<base64url(scope\nemail\nexpiry)>.<HMAC-SHA256 base64url>&p=` — same shape clients expect from real Passport, but self-signed with a random 32-byte key in `ticket.key` (created on first start, mode `0600`; treat it like a secret).
- Scopes: `"messengerclear"` (NS `USR SSO S`), `"contacts"` (ABCH SOAP calls), `"circle"` (base64-wrapped ticket sent back in MSNP18's `USR SHA A`).
- Why signed instead of TokenStore? Windows Live Messenger reuses tickets until they expire and across restarts — an in-memory one-shot store can't serve that. TTL is 24h (`SignedTicketTTL` in passport).

### legacyauth details (MSNP7)

Flow: `USR trID MD5 I email` → server sends salt → client replies with hex `md5(salt+password)` → `AuthenticateMD5` compares.
Since bcrypt can't be reversed, LFM stores a per-user fixed salt plus the derived hash, computed whenever plaintext is available (`-adduser`, `-chpass`, or any successful Passport/RST login). If the value leaks, an attacker can log in from 3.x/4.x clients (without learning the password) — set `LFM_LEGACY_MD5=off` to refuse it and erase stored values. Unknown users get a deterministic **fake salt** derived via HMAC with a per-process random key, so user existence doesn't leak through the salt value; those logins always fail.

### protocols / translate details

- `SupportedProtocols`: MSNP7–11 and 18 (7.5 connects as 11). `NegotiateProtocol` picks the first version *in the client's offer order* that LFM knows — clients list newest-first, and answering with an unsupported version makes them disconnect (`0x81000305`).
- `CVRClientVersion` extracts the client's own version string from `CVR ... MSNMSGR <ver> ...`; servers echo it back as recommended/minimum so the client never shows "update required".
- `ClientInfo`: protocol number + 32-bit clientid from CHG; top 4 bits = MSNC generation (6.2→3, 7.0→4, 7.5→5). `Has(CapNudge)` is true for MSNP11+ or MSNC≥4.
- `AdaptMessage(body, to)`: if the body is a `text/x-msnmsgr-datacast` and the receiver can't render datacasts, known IDs become text notices (1=nudge, 2=wink, 3=voice clip); unknown datacasts return `nil`, meaning "don't deliver". Plain MIME bodies pass through untouched.

## 日本語

### TL;DR

| ファイル | 内容 | 利用者 |
|---|---|---|
| [userstore.go](../src/core/userstore.go) | JSONファイルのユーザーデータベース: アカウント・パスワード・連絡先(FL/AL/BL/RLリスト)・プライバシー設定 | NS/SB/Passport経由で全サーバー。`main.go` の `lfm -adduser` 系CLIからも |
| [groups.go](../src/core/groups.go) | UserStore上のコンタクトグループCRUD(MSNP8/9は数値ID、MSNP10以降はGUID) | notificationサーバーのリスト系コマンド |
| [tokens.go](../src/core/tokens.go) | スコープ+TTL付きのメモリ内使い捨てトークン(`TokenStore`) | Passportチケット→NS。SB CKIキー・RNG招待キー→SB |
| [tickets.go](../src/core/tickets.go) | Windows Live Messenger向けのHMAC-SHA256署名済み・再利用可能チケット(`SignedTickets`、鍵は `data/ticket.key`) | passport(発行)、notification + passport/ABCH(検証) |
| [legacyauth.go](../src/core/legacyauth.go) | MSNP7のMD5チャレンジレスポンス認証値(`md5(salt+password)`)をユーザーごとに保存 | notificationサーバー。パスワード変更時と最新クライアントでのログイン成功時に作成 |
| [protocols.go](../src/core/protocols.go) | `SupportedProtocols` マップ、`NegotiateProtocol`、`CVRClientVersion` | dispatch + notificationサーバー |
| [translate.go](../src/core/translate.go) | `ClientInfo`(ログイン中ユーザーのクライアント世代)と `AdaptMessage`(旧クライアント向けにdatacastを書き換え) | switchboardサーバーの中継経路 |
| [event.go](../src/core/event.go)、[eventbus.go](../src/core/eventbus.go) | 「Lingua Franca」共通イベントモデル(`InternalEvent`、`EventType`、`Capability`、`EventBus`)— **現状はスケルトンで、どのサーバーからも未使用**(SBは直接中継)。将来のAdapter方式設計用 | まだ誰もいない |

### UserStoreの詳細

- 1つのJSONファイル(ユーザーのリスト)を裏に持つ。メールはキーになり、内部では小文字化される(`normalizeEmail`)。
- **ホットリロード**: 読み書きのたびに `stat` でファイルを確認し、最終読込/保存以降に mtime か size が変わっていれば(例: 別プロセスで `lfm -adduser` を実行した)ディスクから読み直す。保存は `<path>.tmp` に書いてからrenameするので、読み手は半端なファイルを見ない。
- **パスワード**: bcrypt(`$2...`)。旧形式のSHA-256ハッシュも受け付け、次のログイン成功時に透過的にbcryptへ更新する([verifyPassword](../src/core/userstore.go))。存在しないユーザーに対してもダミーのbcrypt照合を行うため応答時間が変わらない(ユーザー列挙対策)。`ChangePassword`/`SetProfile` でも同じ仕掛け。
- **連絡先**: 各連絡先はメール・表示名・GUID・所属リスト(`FL`、`AL`、`BL`、`RL`)・任意のグループ所属を持つ。グループ値 `"default"`(`DefaultGroup`)はMSNP8/9の暗黙のグループ0(「その他の連絡先」)を意味し、空も同じ意味。
- `Get()` は意図的にメール・表示名・プライバシーのみ返す — ハッシュは絶対に含めない。

### TokenStoreの詳細

スコープは3種類([tokens.go](../src/core/tokens.go) の定数):

| スコープ | 発行元 | 検証元 | 意味 |
|---|---|---|---|
| `"passport"` | ログイン成功時のPassportsサーバー | NS の `USR ... TWN S` / RST.srf発の使い捨てチケット | コンパクトなPassportチケット(`t=...&p=`) |
| `"sb-usr"` | NS の `XFR SB`(TTL 2分) | SB の `USR trID email cki` | ユーザーがSBでチャットセッションを開く権利 |
| `"sb-ans:<sessionID>"` | SB の `CAL`(TTL 2分、招待相手ごと) | SB の `ANS trID email key <session>` | 特定の会話1件だけの招待/応答キー |

`Consume()` は成否にかかわらずトークンを削除する — トークンは厳密に使い捨てでスコープ-checked なので、盗んだCKIをANSで再利用することはできない。期限切れエントリは `Put` のたびに遅延整理される。

### SignedTicketsの詳細

- 形式: `t=<base64url(scope\nメール\n有効期限)>.<HMAC-SHA256のbase64url>&p=` — クライアントが本物のPassportからExpectする形と同じだが、`ticket.key`(初回起動時に生成、モード `0600`)のランダム32バイト鍵で自己署名している。秘密として扱うこと。
- スコープ: `"messengerclear"`(NS の `USR SSO S`)、`"contacts"`(ABCH SOAP呼び出し)、`"circle"`(MSNP18 の `USR SHA A` でbase64包して送り返されるチケット)。
- なぜTokenStoreではなく署名なのか? Windows Live Messengerは期限まで(そして再起動をまたいで)同じチケットを使い回すため、メモリ上の使い捨てストアでは対応できない。TTLは24時間(passportの `SignedTicketTTL`)。

### legacyauthの詳細(MSNP7)

流れ: `USR trID MD5 I email` → サーバーがsaltを送る → クライアントがhex `md5(salt+password)` を返す → `AuthenticateMD5` で比較。
bcryptは復元できないため、LFMはユーザーごとに固定のsaltとそこから導いたハッシュを保存し、平文が手に入るタイミング(`-adduser`、`-chpass`、またはPassport/RSTログインの成功時)に計算する。この値が漏れると、攻撃者は3.x/4.xクライアントからログインできてしまう(パスワードそのものは分からない)。拒否するには `LFM_LEGACY_MD5=off` を設定すると保存値も消える。存在しないユーザーには、プロセスごとのランダム鍵でHMACから導出した決定的な**偽のsalt**を返すため、saltの値からユーザーの有無が漏れない。そのログインは必ず失敗する。

### protocols / translate の詳細

- `SupportedProtocols`: MSNP7〜11 と 18(7.5 は 11 として接続)。`NegotiateProtocol` はクライアント提示順でLFMが対応している最初のバージョンを選ぶ — クライアントは新しい順に並べて送り、非対応を返すと切断される(`0x81000305`)ので注意。
- `CVRClientVersion` は `CVR ... MSNMSGR <ver> ...` からクライアント自身のバージョン文字列を取り出し、サーバーはそれを推奨・最小バージョンとしてエコーする。これでクライアントに「更新してください」と表示されない。
- `ClientInfo`: プロトコル番号 + CHGの32ビットclientid。上位4ビットがMSNC世代(6.2→3、7.0→4、7.5→5)。`Has(CapNudge)` は MSNP11以降 または MSNC≥4 で真。
- `AdaptMessage(body, to)`: ボディが `text/x-msnmsgr-datacast` で受信側がdatacastを描画できない場合、既知のID(1=ナッジ、2=ウインク、3=ボイスクリップ)はテキストの通知文に置き換わる。未知のdatacastは `nil` を返し、「配信しない」意味になる。通常のMIMEボディはそのまま通過する。