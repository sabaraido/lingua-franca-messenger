# Dispatch Server (DS)

The first door clients knock on: TCP `:1863`. Its only real job is version negotiation and
redirecting the client to the Notification Server. See [architecture.md](architecture.md) for
the big picture.

## English

### TL;DR

- One file: [src/servers/dispatch/server.go](../src/servers/dispatch/server.go). Line-oriented, one goroutine per connection, no state kept beyond the chosen protocol number.
- Handles exactly four commands; everything else is just logged and ignored:
  | Command | Response | Notes |
  |---|---|---|
  | `VER trID MSNP10 MSNP9 ...` | `VER trID <chosen> CVR0` | Picks the first client-offered version LFM supports ([core.NegotiateProtocol](../src/core/protocols.go)). No overlap → close connection. |
  | `INF trID` | `INF trID MD5` | MSNP7-and-older asks which auth method exists; only MD5 is offered. |
  | `CVR ...` | `CVR trID <ver> <ver> <ver> http://messenger.msn.com/ http://messenger.msn.com/` | Echoes the client's own version as recommended *and* minimum so no "update Messenger" prompt appears. |
  | `USR ...` (anything) | `XFR trID NS <host>:1864 0 <host>:1863` | Redirects to NS. The trailing own-address is included for MSNP8+ only — older clients' XFR format didn't have it, and 7.0 stops moving if it's missing entirely. |
- The chosen protocol number (`proto`) matters only for the XFR shape; DS does nothing else per-version.
- **Note**: the header comment still calls this a placeholder ("only logs packets"), but the VER/CVR/XFR handling above is real and used by tested clients — trust the code, not that stale comment.

### Flow example (MSNP8 client)

```
>> VER 1 MSNP8 CVR0
<< VER 1 MSNP8 CVR0
>> CVR 2 0x0409 winnt 5.1 i386 MSNMSGR 6.2.0137 MSMSGS user@example.com
<< CVR 2 6.2.0137 6.2.0137 6.2.0137 http://messenger.msn.com/ http://messenger.msn.com/
>> USR 3 ...
<< XFR 3 NS 192.168.1.10:1864 0 192.168.1.10:1863   → client reconnects to NS
```

## 日本語

### TL;DR

- ファイルは1つだけ: [src/servers/dispatch/server.go](../src/servers/dispatch/server.go)。行単位のテキストプロトコルで、接続ごとにgoroutine。選んだプロトコル番号以外は状態を持たない。
- 扱うコマンドは4つだけで、他はログを出して無視する:
  | コマンド | 応答 | 備考 |
  |---|---|---|
  | `VER trID MSNP10 MSNP9 ...` | `VER trID <選ばれた版> CVR0` | クライアントの提示順でLFMが対応する最初のバージョンを選ぶ([core.NegotiateProtocol](../src/core/protocols.go))。重複がなければ接続を閉じる。 |
  | `INF trID` | `INF trID MD5` | MSNP7以前が認証方式を問い合わせる。MD5しか提示しない。 |
  | `CVR ...` | `CVR trID <ver> <ver> <ver> http://messenger.msn.com/ http://messenger.msn.com/` | クライアント自身のバージョンを推奨・最小として返す。これで「Messengerを更新してください」が出ない。 |
  | `USR ...`(何でも) | `XFR trID NS <host>:1864 0 <host>:1863` | NSへリダイレクト。末尾の自サーバーアドレスはMSNP8以降だけ付ける — 古いクライアントのXFR形式には無く、7.0は完全に無いと移動せずに止まる。 |
- 選ばれたプロトコル番号(`proto`)はXFRの形に関係するだけで、DSはバージョンごとにそれ以外をしない。
- **注意**: ファイル冒頭のコメントはまだ「プレースホルダ(パケットをログ出力するだけ)」と書かれているが、上記のVER/CVR/XFR処理は実物でテスト済みクライアントに使われている — 古いコメントではなくコードを信じること。

### フロー例(MSNP8クライアント)

```
>> VER 1 MSNP8 CVR0
<< VER 1 MSNP8 CVR0
>> CVR 2 0x0409 winnt 5.1 i386 MSNMSGR 6.2.0137 MSMSGS user@example.com
<< CVR 2 6.2.0137 6.2.0137 6.2.0137 http://messenger.msn.com/ http://messenger.msn.com/
>> USR 3 ...
<< XFR 3 NS 192.168.1.10:1864 0 192.168.1.10:1863   → クライアントがNSへ再接続
```