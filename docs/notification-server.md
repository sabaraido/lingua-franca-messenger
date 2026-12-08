# Notification Server (NS)

The heart of LFM: TCP `:1864`. Login, presence, contact lists — everything a client does after
the DS redirect lands here. Two files: [server.go](../src/servers/notification/server.go)
(connections, auth, presence) and [lists.go](../src/servers/notification/lists.go) (contact list & group commands).

## English

### TL;DR

- Each TCP connection becomes a `clientSession` registered in `Server.sessions`, guarded by one `RWMutex`. The session's own goroutine writes its fields under `mu.Lock`; everyone else reads under `mu.RLock`. Writes to the socket are serialized per session with `wmu` plus a 10-second write deadline so one dead client can't stall broadcasts.
- **Pre-auth gate**: until logged in, only `VER`, `INF`, `CVR`, `USR`, `PNG`, `OUT` (and payload-carrying variants after auth) are accepted; anything else closes the connection. The email claimed via `USR ... I` is parked in `pendingEmail` and only becomes real (`userEmail`) after ticket verification.
- **Four login methods**, all ending in [completeLogin](../src/servers/notification/server.go):
  | Method | For | Mechanism |
  |---|---|---|
  | `USR TWN I/S` | MSNP8–11 (5.0–7.5) | NS sends a Passport challenge string; client logs into Passport via stunnel and comes back with the ticket, verified against `TokenStore` (`ScopePassport`) |
  | `USR MD5 I/S` | MSNP7 & older (proto < 8) | Salt → hex `md5(salt+password)` challenge-response ([core.UserStore.AuthenticateMD5](../src/core/legacyauth.go)) |
  | `USR SSO I/S` | MSNP13+ / WLM 2009 | Reusable signed ticket (`TicketNS`, issued by RST2.srf); the encrypted nonce response is *not* verified |
  | `USR SHA A` | MSNP18, post-login | Base64-wrapped CircleTicket from ABCH, re-verified to allow "circle" group features |
- **Single-session policy**: on login, older sessions for the same account get `superseded = true`, receive `OUT OTH` and are closed; they won't send FLN on disconnect.
- `completeLogin` sends a version-shaped `USR ... OK` (MSNP7: 2 args; MSNP8/9: name+flags; MSNP10+: flags only) then `sendProfile`: the `text/x-msmsgsprofile` MIME blob as an `MSG Hotmail Hotmail`. Two quirks worth knowing: `ClientPort` is **byte-swapped** (clients compare it against their own to detect NAT and start a UI-freezing UPnP scan on mismatch), and MSNP18 gets extra lines (`SBS 0 null`, `ABCHMigrated: 1`, an empty self-`UBX`) so WLM doesn't wait for address-book migration.
- **Presence model**: status lives in CHG; the first CHG answers with `ILN` lines for all online FL contacts, later changes fan out via `broadcastPresence`. Visibility rules live in three small helpers: `allows()` (BL list + privacy mode), `presenceForLocked()` (viewer must have target in FL) and `visible()`. Personal messages set via UUX are re-sent as `UBX` to MSNP11+ viewers only.
- **Contact lists come in three dialects**, chosen by protocol — see [lists.go](../src/servers/notification/lists.go):
  - MSNP7: every line carries trID/version; entries sent as "index/total" per list.
  - MSNP8/9 ("list versions"): responses carry an integer list version, contacts referenced by email, groups by number, group 0 always exists (`DefaultGroup`).
  - MSNP10+: timestamp instead of version, `N=`/`F=`/`C=` key-value LST lines, GUID references, no group 0.
- **List versions are in-memory** (`listVersion atomic.Int64`) and never persisted; SYN always answers with a version greater than the client's cached one so lists fully re-sync after server restarts.
- `XFR` hands the client an SB address plus a 2-minute CKI key from `TokenStore`; `CAL/RNG` bridging lives in the SB↔NS pair via the `NSNotifier` interface (`SendRNG`, `FriendlyName`, `ClientInfo`).
- Other commands: `BLP` (privacy AL/BL, triggers presence refresh), `GTC` (echoed A/N, not stored server-side), `REA`/`PRP MFN`/`SBP` (friendly-name changes → saved + broadcast), `PNG/QNG` keepalive (`QNG 60` for MSNP9+), `GCF Shields.xml` (returns a permissive config so nothing is feature-blocked), `URL` (dummy 200), `QRY` (accepted, ignored), `ADL/RML` (MSNP18 list sync — parsed but **not applied yet**, TODO).

### Error codes used (lists.go)

`201` invalid parameter · `205` invalid user · `216` not in list · `224` invalid group · `228` group exists · `229` name too long (> 61 chars) · `230` can't remove group 0.

## 日本語

### TL;DR

- TCP接続1本ごとに `clientSession` を作成し `Server.sessions` に登録する。すべての保護は1つの `RWMutex` で行い、セッション自身のgoroutineが `mu.Lock`下でフィールドを書き換え、他は `mu.RLock`下で読む。ソケットへの書き込みはセッションごとに `wmu` と10秒の書き込み期限で直列化し、死んだクライアントがブロードキャストを引きずらないようにする。
- **認証前のゲート**: ログイン完了まで受け付けるのは `VER`、`INF`、`CVR`、`USR`、`PNG`、`OUT` だけ(認証後に届くペイロード付きコマンドを除く)。他は接続を閉じる。`USR ... I` で名乗ったアドレスは `pendingEmail` に一時保管され、チケット照合成功後に初めて本物(`userEmail`)になる。
- **ログイン方式は4種類**、すべて [completeLogin](../src/servers/notification/server.go) で終わる:
  | 方式 | 対象 | 仕組み |
  |---|---|---|
  | `USR TWN I/S` | MSNP8〜11(5.0〜7.5) | NSがPassportチャレンジ文字列を送る。クライアントがstunnel経由でPassportにログインし、チケットを持ち帰って `TokenStore`(`ScopePassport`)で照合 |
  | `USR MD5 I/S` | MSNP7以前(proto < 8) | salt → hex `md5(salt+password)` のチャレンジレスポンス([core.UserStore.AuthenticateMD5](../src/core/legacyauth.go)) |
  | `USR SSO I/S` | MSNP13+ / WLM 2009 | 再利用可能な署名付きチケット(`TicketNS`、RST2.srf発行)。暗号化したnonce応答は**照合しない** |
  | `USR SHA A` | MSNP18、ログイン後 | ABCHから来たbase64包みのCircleTicketを再検証し「サークル」グループ機能を通す |
- **単一セッション方針**: ログイン時に同一アカウントの古いセッションには `superseded = true` を立てて `OUT OTH` を送り閉じる。切断時のFLNも送らない。
- `completeLogin` はバージョンに応じた形の `USR ... OK`(MSNP7: 引数2つ、MSNP8/9: 表示名+フラグ、MSNP10以降: フラグのみ)を送り、続けて `sendProfile`: `text/x-msmsgsprofile` のMIMEブロックを `MSG Hotmail Hotmail` で送る。押さえておくべき癖が2つ: `ClientPort` は**バイトスワップ済み**(クライアントは自分のアドレスと比較してNAT判定をし、食い違うとUPnP探索でUIが固まる)、MSNP18には追加行(`SBS 0 null`、`ABCHMigrated: 1`、空の自分宛 `UBX`)を付けてWLMがアドレス帳移行を待たないようにする。
- **在席モデル**: 状態はCHGに載る。最初のCHGへの応答としてオンラインFL連絡先全員の `ILN` を送り、以降の変更は `broadcastPresence` で配る。可視性ルールは小さなヘルパー3つ: `allows()`(BLリスト+プライバシー設定)、`presenceForLocked()`(viewerのFLにtargetがいること)、`visible()`。UUXで設定したパーソナルメッセージはMSNP11以降の viewer へのみ `UBX` で再送される。
- **コンタクトリストは3つの方言**があり、プロトコルで使い分ける — [lists.go](../src/servers/notification/lists.go) 参照:
  - MSNP7: すべての行にtrID/バージョン。各リストの項目を「何件目/全何件」で送る。
  - MSNP8/9(「リスト版数」): 応答に整数のリストバージョン。連絡先はメール、グループは番号で指し、グループ0(`DefaultGroup`)が常に存在する。
  - MSNP10以降: バージョンの代わりにタイムスタンプ。`N=`/`F=`/`C=` キーバリュー形式のLST行、GUID参照、グループ0なし。
- **リスト版数はメモリ上**(`listVersion atomic.Int64`)で永続化しない。SYNでは必ずクライアントのキャッシュより大きい値を返し、サーバー再起動後にフル同期させる。
- `XFR` はSBアドレスと `TokenStore` の2分CKIキーを渡す。`CAL/RNG` の仲介はSB↔NSのペアが `NSNotifier` インターフェース(`SendRNG`、`FriendlyName`、`ClientInfo`)で結んで行われる。
- その他のコマンド: `BLP`(プライバシーAL/BL。変更時に在席を再送)、`GTC`(A/Nをエコーするだけでサーバー側には保持しない)、`REA`/`PRP MFN`/`SBP`(表示名変更 → 保存してブロードキャスト)、`PNG/QNG` キープアライブ(MSNP9以降は `QNG 60`)、`GCF Shields.xml`(何も制限しない設定を返す)、`URL`(ダミーの200)、`QRY`(受理して無視)、`ADL/RML`(MSNP18のリスト同期 — パースするが**まだ反映しない**、TODO)。

### エラーコード(lists.go)

`201` 引数不正 ・ `205` ユーザー不正 ・ `216` リストにない ・ `224` グループ不正 ・ `228` グループが既に存在 ・ `229` 名前が長すぎる(61文字超) ・ `230` グループ0は削除不可。