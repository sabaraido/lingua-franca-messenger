# Side Servers: DNS & Web

Two small optional helpers started by [main.go](../src/main.go): the built-in DNS server that removes the need to edit clients' `hosts` files, and the web server that feeds 7.0/7.5 their client config. Files: [servers/dns/server.go](../src/servers/dns/server.go), [servers/web/server.go](../src/servers/web/server.go) + [msgrconfig.go](../src/servers/web/msgrconfig.go).

## English

### DNS server (UDP, default `<LFM_PUBLIC_HOST>:53`)

**TL;DR:** answers A-record queries for MSN-related domains with the LFM server IP so clients connect here instead of Microsoft; everything else is forwarded to `LFM_DNS_UPSTREAM` if set, otherwise answered NXDOMAIN immediately.

- Hand-written minimal DNS: parses only the header + first question (`parseQuestion`, no compression pointers in names accepted) and builds the reply with a name-compression pointer back into the question section (`buildResponse`). UDP only; broken packets are silently dropped.
- Zones: `DefaultZones` = `messenger.hotmail.com`, `passport.com`, `passport.net`, `login.live.com`, `contacts.msn.com`; extendable via `LFM_DNS_EXTRA_ZONES`. Matching is suffix-based, so all subdomains hit too (`nexus.passport.com`, etc.).
- In-zone queries: A/IN → the answer IP; any other type (AAAA...) → NOERROR with no records ("name exists, record doesn't") instead of NXDOMAIN.
- Outside zones: forward once to upstream (2s timeout) or return NXDOMAIN right away. The instant NXDOMAIN matters on offline LANs — otherwise clients hang waiting for unreachable Microsoft DNS servers.
- Deliberately binds only the public IP by default so it doesn't collide with a host resolver listening on 127.0.0.53. Disable entirely with `LFM_DNS_ADDR=off` (then use the client `hosts` file approach from the README).

### Web server (TCP, default `:80`)

**TL;DR:** a logged-everything mini HTTP server for things clients fetch over plain HTTP — currently only `Config/MsgrConfig.asmx` (`GetClientConfig`). Unknown paths get 404.

- `ServeHTTP` logs method/host/path plus SOAPAction/User-Agent and the (truncated, ≤2 KiB) body of every request, so it doubles as a "what is this client asking for" discovery tool.
- `writeBody` always sets an explicit `Content-Length`: 7.0/7.5 clients can't read chunked responses and would keep showing their stale cached copy instead.
- [MsgrConfigHandler](../src/servers/web/msgrconfig.go) answers the SOAP `GetClientConfig` call: reads `<CLCID>` from the request to pick a market (`0409`→en-US, `0411`→ja-JP), and returns a minimal config XML wrapped as an escaped ASMX string result. Notably it does **not** publish game/activity listings (AppDirConfig) — arbitrary web content in there is a bad idea; without any response the client would just keep retrying periodically, so "minimal valid answer" is the point.

## 日本語

### DNSサーバー(UDP、既定 `<LFM_PUBLIC_HOST>:53`)

**TL;DR:** MSN関連ドメインへのAレク query にLFMサーバーのIPを答え、クライアントをMicrosoftではなくここへ向ける。それ以外は `LFM_DNS_UPSTREAM` が設定されていれば転送、未設定なら即座にNXDOMAIN。

- 手書きの最小DNS: ヘッダーと最初の質問だけを読む(`parseQuestion`、名前の圧縮ポインタは受け付けない)し、応答は質問セクションへの圧縮ポインタを付けて作る(`buildResponse`)。UDPのみ。壊れたパケットは無言で捨てる。
- ゾーン: `DefaultZones` = `messenger.hotmail.com`、`passport.com`、`passport.net`、`login.live.com`、`contacts.msn.com`。`LFM_DNS_EXTRA_ZONES` で追加可能。マッチはサフィックス方式なのでサブドメインも全部かかる(`nexus.passport.com` など)。
- ゾーン内のクエリ: A/IN → 応答IP。他の型(AAAAなど)→ レコードなしのNOERROR(NXDOMAINではなく「名前はあるがレコードがない」)。
- ゾーン外: アップストリームへ1回転送(2秒タイムアウト)、またはすぐNXDOMAIN。即NXDOMAINが重要なのはオフラインLAN — さもないとクライアントは到達できないMicrosoftのDNSサーバーを待ち続けて固まるため。
- 既定では公開IPにのみバインドし、ホスト側のリゾルバ(127.0.0.53)との衝突を避ける。`LFM_DNS_ADDR=off` で完全に無効化(その場合はREADMEのクライアント `hosts` ファイル方式を使う)。

### Webサーバー(TCP、既定 `:80`)

**TL;DR:** クライアントが平文HTTPで取りに来るものを扱う、すべてログする小さなHTTPサーバー。現状は `Config/MsgrConfig.asmx`(`GetClientConfig`)のみ。未知のパスは404。

- `ServeHTTP` は全リクエストのメソッド/ホスト/パスとSOAPAction/User-Agent、および(切り詰めた2KiB以内の)ボディをログする。「このクライアントは何を要求しているか」の調査ツールも兼ねている。
- `writeBody` は必ず明示的な `Content-Length` を付ける: 7.0/7.5クライアントはchunked応答を読めず、代わりに古いキャッシュの一覧を出し続けてしまうため。
- [MsgrConfigHandler](../src/servers/web/msgrconfig.go) はSOAPの `GetClientConfig` に応答する: リクエストの `<CLCID>` から市場を選ぶ(`0409`→en-US、`0411`→ja-JP)し、最小限の設定XMLをASMXの文字列戻り値としてエスケープして返す。特筆すべきはゲーム・アクティビティの一覧(AppDirConfig)を**載せない**こと — 中身がWebページで何でも載せられてしまう場所なので載せない。無応答だとクライアントが間隔を空けながら取り直し続けるので、"最小限の有効な応答を返す" ことが趣旨である。