# Switchboard Server (SB)

TCP `:1865`. Chat sessions between users: invites, joins, message relay. One file: [src/servers/switchboard/server.go](../src/servers/switchboard/server.go).

## English

### TL;DR

- A `sbSession` is one chat room (id = 8 random hex bytes) holding a set of `sbConn`s keyed by lowercased email. Sessions live in a map guarded by the server mutex and are deleted when the last member leaves.
- **How you get into a session** — two doors, both token-checked:
  - `USR trID email cki` (start your own conversation): CKI key issued earlier by NS's `XFR SB`, scope `"sb-usr"`. Success → new session, `USR ... OK`.
  - `ANS trID email key <sessionID>` (join an invitation): invite key issued per-invitee by `CAL`, scope `"sb-ans:<sessionID>"`. Success → joiner receives `IRO` lines for existing members + `ANS ... OK`; existing members receive `JOI`. Either door with a bad token → error `911` and disconnect.
- **Inviting (CAL)**: if target is already in the session → `215`; otherwise SB asks NS via `NSNotifier.SendRNG` — NS checks the target is online/visible/not-blocking-caller, pushes an `RNG <session> <sbAddr> CKI <key> <callerEmail> <name>` line to them, and only then does SB answer `CAL ... RINGING <session>`. Target unreachable → `217`. The invite key has a 2-minute TTL.
- **Message relay (MSG)**: `MSG trID [A|N|D|U] len\r\n<body>` bodies are read raw (`io.ReadFull`, max 64 KiB — spec says 1664 bytes but LFM is generous). Each other member gets a fresh header line with the *sender's* email/name; `A`/`D` types also get an `ACK`. Message bodies are never logged.
- **Cross-version adaptation** happens here: before writing, each receiver's generation is looked up (`NS.ClientInfo`) and [core.AdaptMessage](../src/core/translate.go) rewrites datacasts (nudge id 1 / wink id 2 / voice clip id 3) into plain-text notices for clients that can't render them; unknown datacasts are dropped entirely.
- Keepalive: `PNG` → immediate `QNG`. `OUT` closes the connection. Disconnects send `BYE <email>` to remaining members (idempotent, so double-close is safe).
- Display names come from NS (`FriendlyName`) at join time and are URL-escaped MSNP-style (spaces as `%20`, via `escapeName`).

### Invite + chat flow

```
caller                                SB                                  callee/NS
  | USR trID me CKI <cki>            |                                      |
  |<---------- USR OK --------------|  session created                      |
  | CAL trID bob@...                 |                                      |
  |                                  |-- SendRNG(bob, ...) ---------------->| NS: RNG bob online?
  |<--------- CAL RINGING <sess> ---|<----------- ok ----------------------| (NS pushed RNG line to bob)
  |                                  |        bob: USR + ANS trID bob key <sess>
  |<------------- IRO/JOI ----------|-----------> ANS OK -> bob joins      |
  | MSG trID A len<body>             |                                      |
  |---------------- relayed to all others (adapted per receiver) ---------->|
```

## 日本語

### TL;DR

- `sbSession` はチャットルーム1つ分(id = ランダムな8バイトのhex)。参加者は小文字化したメールをキーにした `sbConn` の集合で、サーバーmutexが守るマップに置き、最後の人が抜けたら削除する。
- **セッションに入る入り口**は2つで、どちらもトークン照合必須:
  - `USR trID email cki`(自分で会話を始める): NSの `XFR SB` が先に発行したCKIキー、スコープ `"sb-usr"`。成功すると新しいセッションを作り `USR ... OK` を返す。
  - `ANS trID email key <sessionID>`(招待に応じる): `CAL` が招待相手ごとに発行したキー、スコープ `"sb-ans:<sessionID>"`。成功すると参加者は既存メンバーの `IRO` 行 + `ANS ... OK` を受け、既存メンバーは `JOI` を受け取る。どちらの入り口でもトークンが不正ならエラー `911` で切断。
- **招待(CAL)**: 対象が既にセッションにいる場合は `215`。そうでなければSBが `NSNotifier.SendRNG` 経由でNSに依頼する — NSは対象がオンライン・可視・呼び出し元をブロックしていないことを確認し、`RNG <session> <sbAddr> CKI <key> <callerEmail> <name>` の行をプッシュしてから初めてSBが `CAL ... RINGING <session>` に応答する。対象に届かなければ `217`。招待キーのTTLは2分。
- **メッセージ中継(MSG)**: `MSG trID [A|N|D|U] len\r\n<body>` のボディは生で読む(`io.ReadFull`、上限64KiB — 仕様は1664バイトだがLFMには余裕を持たせる)。他の参加者には送信者のメール/名前を載せた新しいヘッダー行を付けて配送。`A`/`D` タイプには `ACK` も返す。本文はログに残さない。
- **バージョンをまたぐ変換**はここで行われる: 書き込む前に受信側の世代を引き当て(`NS.ClientInfo`)、[core.AdaptMessage](../src/core/translate.go) がdatacast(ナッジid 1 / ウインクid 2 / ボイスクリップid 3)を描画できないクライアントにはプレーンテキストの通知文へ書き換える。未知のdatacastは完全に破棄。
- キープアライブ: `PNG` → 即座に `QNG`。`OUT` は切断。切断時は残りの参加者に `BYE <email>` を送る(冪等なので二重呼び出しでも安全)。
- 表示名は参加時にNSから取得(`FriendlyName`)し、MSNP形式でURLエスケープする(`escapeName`、スペースは `%20`)。

### 招待＋チャットのフロー

```
呼び出す側                                SB                                  呼ばれる側/NS
  | USR trID me CKI <cki>            |                                      |
  |<---------- USR OK --------------|  セッション作成                      |
  | CAL trID bob@...                 |                                      |
  |                                  |-- SendRNG(bob, ...) ---------------->| NS: bobはオンライン?
  |<--------- CAL RINGING <sess> ---|<----------- ok ----------------------| (NSがbobにRNGの行をプッシュ)
  |                                  |        bob: USR + ANS trID bob key <sess>
  |<------------- IRO/JOI ----------|-----------> ANS OK -> bob参加        |
  | MSG trID A len<body>             |                                      |
  |---------------- 他全員へ中継(受信側ごとにAdaptMessageで変換) -------->|
```