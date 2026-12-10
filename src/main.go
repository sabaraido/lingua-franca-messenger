package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/sabaraido/lingua-franca-messenger/src/core"
	"github.com/sabaraido/lingua-franca-messenger/src/servers/dispatch"
	"github.com/sabaraido/lingua-franca-messenger/src/servers/dns"
	"github.com/sabaraido/lingua-franca-messenger/src/servers/notification"
	"github.com/sabaraido/lingua-franca-messenger/src/servers/passport"
	"github.com/sabaraido/lingua-franca-messenger/src/servers/switchboard"
	"github.com/sabaraido/lingua-franca-messenger/src/servers/web"
)

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	usersPath := getEnv("LFM_USERS_PATH", "/app/data/users.json")

	addUser := flag.String("adduser", "", "email:password:friendlyname 形式でユーザーを追加/更新して終了する")
	chpass := flag.String("chpass", "", "email:oldpassword:newpassword 形式のパスワード変更(旧パスワードが一致する場合のみ)して終了する")
	setprofile := flag.String("setprofile", "", "email:password:description[:tag1,tag2] 形式のプロフィール説明・興味タグ更新(パスワードが一致する場合のみ)して終了する")
	finduser := flag.String("finduser", "", "プロフィール説明文・メールアドレス・興味タグに部分一致するユーザーを検索して表示し終了する(空ならランダム選択)")
	count := flag.Int("count", 1, "-finduser と併用する場合の最大表示件数(1未満なら全件)")
	flag.Parse()

	store, err := core.NewUserStore(usersPath)
	if err != nil {
		log.Fatalf("userstore init failed: %v", err)
	}
	// 3.x・4.x・Windows Messenger 4.x(MSNP7以前)のMD5認証。LFM_LEGACY_MD5=off で無効化
	store.LegacyMD5 = getEnv("LFM_LEGACY_MD5", "on") != "off"

	if *addUser != "" {
		email, password, friendlyName, perr := parseAddUser(*addUser)
		if perr != nil {
			log.Fatalf("invalid -adduser value: %v", perr)
		}
		if err := store.AddUser(email, password, friendlyName); err != nil {
			log.Fatalf("failed to add user: %v", err)
		}
		fmt.Printf("user added: %s (%s)\n", email, friendlyName)
		return
	}

	if *chpass != "" {
		email, oldPassword, newPassword, perr := parseChpass(*chpass)
		if perr != nil {
			log.Fatalf("invalid -chpass value: %v", perr)
		}
		if err := store.ChangePassword(email, oldPassword, newPassword); err != nil {
			log.Fatalf("failed to change password: %v", err)
		}
		fmt.Printf("password changed: %s\n", email)
		return
	}

	if *setprofile != "" {
		email, password, description, tags, perr := parseSetprofile(*setprofile)
		if perr != nil {
			log.Fatalf("invalid -setprofile value: %v", perr)
		}
		if err := store.SetProfile(email, password, description, tags); err != nil {
			log.Fatalf("failed to set profile: %v", err)
		}
		fmt.Printf("profile updated: %s\n", email)
		return
	}

	// -finduser は値が空でも「ランダム選択の実行」として扱うため、フラグ自体が指定されたかを判定する
	finduserGiven := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "finduser" {
			finduserGiven = true
		}
	})
	if finduserGiven {
		profiles := store.SearchProfiles(*finduser, *count)
		if len(profiles) == 0 {
			fmt.Println("no users found")
			return
		}
		for _, p := range profiles {
			fmt.Printf("%s (%s)\n", p.Email, p.FriendlyName)
			if p.Description != "" {
				fmt.Printf("  %s\n", p.Description)
			}
			if len(p.InterestTags) > 0 {
				fmt.Printf("  tags: %s\n", strings.Join(p.InterestTags, ", "))
			}
		}
		return
	}

	log.Println("LFM (Lingua Franca Messenger) starting...")

	dsAddr     := getEnv("LFM_DS_ADDR", ":1863")
	nsListenAddr := getEnv("LFM_NS_ADDR", ":1864")
	sbListenAddr := getEnv("LFM_SB_ADDR", ":1865")
	publicHost  := getEnv("LFM_PUBLIC_HOST", "127.0.0.1")

	nsPublicAddr := publicHost + ":1864"
	sbPublicAddr := publicHost + ":1865"

	// Passportチケット・SBキーなど、サーバー間で受け渡す使い捨てトークン
	tokens := core.NewTokenStore()
	// Windows Live Messenger 向けの、期限まで使い回すチケット。鍵はユーザーファイルと同じ場所に置く
	tickets, err := core.LoadSignedTickets(filepath.Join(filepath.Dir(usersPath), "ticket.key"))
	if err != nil {
		log.Fatalf("ticket key: %v", err)
	}

	sb := switchboard.New(sbListenAddr, tokens)
	sb.PublicAddr = sbPublicAddr

	ns := notification.New(nsListenAddr, sbPublicAddr, store, tokens)
	ns.Tickets = tickets
	sb.NS = ns

	ds := dispatch.New(dsAddr, nsPublicAddr)
	ds.PublicAddr = publicHost + ":1863"
	if _, port, err := net.SplitHostPort(dsAddr); err == nil && port != "" {
		ds.PublicAddr = net.JoinHostPort(publicHost, port)
	}
	ps := passport.New("127.0.0.1:8080", store, tokens)
	ps.Tickets = tickets

	errCh := make(chan error, 6)

	go func() { errCh <- ds.ListenAndServe() }()
	go func() { errCh <- ns.ListenAndServe() }()
	go func() { errCh <- ps.ListenAndServe() }()
	go func() { errCh <- sb.ListenAndServe() }()

	// DNS: MSN関連ドメインをこのサーバーへ向ける(クライアントのhosts編集が不要になる)。
	// ホスト側のsystemd-resolved(127.0.0.53:53)と衝突しないよう、既定では公開IPだけで待ち受ける。
	// LFM_DNS_ADDR=off で無効化。
	if dnsAddr := getEnv("LFM_DNS_ADDR", publicHost+":53"); dnsAddr != "off" {
		answerIP := net.ParseIP(publicHost)
		if answerIP == nil || answerIP.To4() == nil {
			log.Fatalf("LFM_PUBLIC_HOST must be an IPv4 address for DNS (got %q)", publicHost)
		}
		dnsServer := dns.New(dnsAddr, answerIP, os.Getenv("LFM_DNS_UPSTREAM"))
		// LFM_DNS_EXTRA_ZONES=msn.com,... で、LFMへ向けるドメインを追加する
		for _, z := range strings.Split(os.Getenv("LFM_DNS_EXTRA_ZONES"), ",") {
			if z = strings.TrimSpace(z); z != "" {
				dnsServer.Zones = append(dnsServer.Zones, strings.ToLower(z))
			}
		}
		go func() { errCh <- dnsServer.ListenAndServe() }()
	}

	// Web: クライアント設定などHTTPで配信するもの。LFM_WEB_ADDR=off で無効化
	if webAddr := getEnv("LFM_WEB_ADDR", ":80"); webAddr != "off" {
		webServer := web.New(webAddr)
		webServer.Handle("/Config/MsgrConfig.asmx", web.MsgrConfigHandler())
		go func() { errCh <- webServer.ListenAndServe() }()
	}

	if err := <-errCh; err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func parseAddUser(s string) (email, password, friendlyName string, err error) {
	parts := splitN3(s, ':')
	if len(parts) < 2 {
		return "", "", "", fmt.Errorf("expected email:password[:friendlyname], got %q", s)
	}
	email = parts[0]
	password = parts[1]
	if len(parts) >= 3 {
		friendlyName = parts[2]
	} else {
		friendlyName = localPart(email)
	}
	return email, password, friendlyName, nil
}

func parseChpass(s string) (email, oldPassword, newPassword string, err error) {
	parts := splitN3(s, ':')
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", "", fmt.Errorf("expected email:oldpassword:newpassword, got %q", s)
	}
	return parts[0], parts[1], parts[2], nil
}

// parseSetprofile は email:password:description[:tags] を解析する。
// tags 欄がある場合のみカンマ区切りで興味タグを置き換える(空ならクリア)。
// ない場合は nil を返し、既存のタグは変更されない。
func parseSetprofile(s string) (email, password, description string, tags []string, err error) {
	parts := splitN(s, ':', 4)
	if len(parts) < 3 || parts[0] == "" || parts[1] == "" {
		return "", "", "", nil, fmt.Errorf("expected email:password:description[:tags], got %q", s)
	}
	email = parts[0]
	password = parts[1]
	description = parts[2]
	if len(parts) >= 4 {
		tags = []string{}
		for _, t := range strings.Split(parts[3], ",") {
			if t = strings.TrimSpace(t); t != "" {
				tags = append(tags, t)
			}
		}
	}
	return email, password, description, tags, nil
}

func splitN3(s string, sep byte) []string {
	return splitN(s, sep, 3)
}

// splitN は sep で最大 n-1 回まで分割する。最後の要素は残りの全体。
func splitN(s string, sep byte, n int) []string {
	var result []string
	start := 0
	count := 0
	for i := 0; i < len(s); i++ {
		if s[i] == sep && count < n-1 {
			result = append(result, s[start:i])
			start = i + 1
			count++
		}
	}
	result = append(result, s[start:])
	return result
}

func localPart(email string) string {
	for i := 0; i < len(email); i++ {
		if email[i] == '@' {
			return email[:i]
		}
	}
	return email
}