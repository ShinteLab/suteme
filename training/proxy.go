package training

// プロキシの裏での接続元の割り出し。
//
// **ローカル（学習・削除・設定・画面を開く相手）は「このマシンから来た接続」だけ。**
// プロキシの裏では接続元が常にプロキシになるので、RemoteAddr だけを見ると
// localhost のプロキシを通った全員がローカルになり、学習・削除・設定まで開いてしまう。
// そこでプロキシのヘッダ（X-Forwarded-For / Forwarded / X-Real-IP）をたどって本当の接続元を割り出す。
//
//   - **ヘッダを信じるのは、直接つながってきた相手が localhost か、信頼するプロキシ
//     （`-trusted-proxy`）のときだけ。** それ以外の相手が `X-Forwarded-For: 127.0.0.1` を
//     名乗っても無視する
//   - **localhost は常に信頼する**（書かなくてよい。書くとエラー）。このマシンのプロセスは
//     ヘッダを付けずにつなげば元からローカルなので、信頼しても新たに開くものは無い
//   - **信頼するプロキシは接続元を割り出すのにだけ使う。ローカルの範囲は広げない。**
//     別のマシンのプロキシを通ってきた相手は、どこから来ても別のマシンからの接続
//   - **ヘッダの中の 127.0.0.1 は、それを書いたマシンの localhost。** このマシンの中を通ってきた
//     間（直接の相手もそこまでの値もすべて localhost）だけローカルとして読む。別のマシンの
//     プロキシが「接続元は 127.0.0.1」と書いてきたら、それはそのプロキシのマシン自身（ローカルではない）
//
// ⚠️ **プロキシがどのヘッダも付けなければ見分けられない**（localhost のプロキシを通った全員がローカルになる）。
// nginx は既定で付けないので `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;` が要る。
// ⚠️ **ヘッダを付けずに localhost へつなぐトンネル**（`ssh -R` / `-L`・エディタのポート転送など）も
// ただのローカル接続に見える。「localhost ならローカル」という考え方そのものの限界で、ヘッダでは直せない

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
)

var (
	trustedMu      sync.RWMutex
	trustedProxies []*net.IPNet
)

// ParseTrustedProxies は信頼するプロキシ（IP か CIDR）を読む。空の要素は飛ばす。
// **localhost は書けない**（常に信頼する。CIDR がたまたま localhost を含むのは構わないが、
// 含んでいても localhost をプロキシとしては扱わない。`isTrustedProxy`）
func ParseTrustedProxies(list []string) ([]*net.IPNet, error) {
	var nets []*net.IPNet
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		var n *net.IPNet
		if strings.Contains(s, "/") {
			_, cidr, err := net.ParseCIDR(s)
			if err != nil {
				return nil, fmt.Errorf("信頼するプロキシ %q が IP でも CIDR でもありません", s)
			}
			n = cidr
		} else {
			ip := net.ParseIP(strings.TrimSuffix(strings.TrimPrefix(s, "["), "]"))
			if ip == nil {
				return nil, fmt.Errorf("信頼するプロキシ %q が IP でも CIDR でもありません", s)
			}
			bits := 128
			if v4 := ip.To4(); v4 != nil {
				ip, bits = v4, 32
			}
			n = &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)}
		}
		if n.IP.IsLoopback() {
			return nil, fmt.Errorf("信頼するプロキシに localhost（%s）は書きません。このマシンからの接続は常に信頼します", s)
		}
		nets = append(nets, n)
	}
	return nets, nil
}

// setTrustedProxies は信頼するプロキシを差し替える（nil で無し）
func setTrustedProxies(nets []*net.IPNet) {
	trustedMu.Lock()
	trustedProxies = nets
	trustedMu.Unlock()
}

// isTrustedProxy は ip が信頼する（別のマシンの）プロキシかを返す。**localhost は常に false**
// （localhost を信頼するのは直接の相手としてだけ。ヘッダの中の 127.0.0.1 は別のマシンの localhost でありうる）
func isTrustedProxy(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() {
		return false
	}
	trustedMu.RLock()
	defer trustedMu.RUnlock()
	for _, n := range trustedProxies {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// isLocal はリクエストがこのマシンから来たかを返す（`requestClient`）
func isLocal(r *http.Request) bool {
	_, local := requestClient(r)
	return local
}

// clientString はログに出す接続元（割り出せなければ "unknown"）
func clientString(r *http.Request) string {
	if ip, _ := requestClient(r); ip != nil {
		return ip.String()
	}
	return "unknown"
}

// requestClient はリクエストの本当の接続元と、それがこのマシンかを返す。
// 接続元が分からなければ nil（ローカルではない）。
//
//   - 直接の相手が localhost でも信頼するプロキシでもなければ、ヘッダを見ずにその相手を返す
//   - 接続元を書くヘッダ（`X-Forwarded-For` / `Forwarded` / `X-Real-IP`）は、それぞれ右端から
//     たどる（`walkChain`）。**すべてがこのマシンを指すときだけ**ローカル。
//     返す接続元は、外を指したものがあればその最初のもの
//   - 接続元を書かず、プロキシを通った印だけ（`X-Forwarded-Host` / `X-Forwarded-Proto`）なら、
//     接続元が分からないので nil
func requestClient(r *http.Request) (net.IP, bool) {
	hop := hostIP(r.RemoteAddr)
	if hop == nil {
		return nil, false
	}
	onMachine := hop.IsLoopback()
	if !onMachine && !isTrustedProxy(hop) {
		return hop, false
	}
	h := r.Header
	var chains [][]string
	if vs := h.Values("X-Forwarded-For"); len(vs) > 0 {
		chains = append(chains, splitList(vs))
	}
	if vs := h.Values("Forwarded"); len(vs) > 0 {
		var fs []string
		for _, e := range splitList(vs) {
			fs = append(fs, forwardedFor(e))
		}
		chains = append(chains, fs)
	}
	if vs := h.Values("X-Real-IP"); len(vs) > 0 {
		chains = append(chains, []string{vs[len(vs)-1]})
	}
	if len(chains) == 0 {
		if h.Get("X-Forwarded-Host") != "" || h.Get("X-Forwarded-Proto") != "" {
			return nil, false
		}
		return hop, onMachine
	}
	var client net.IP
	local := true
	for i, c := range chains {
		ip, l := walkChain(onMachine, c)
		if i == 0 || (local && !l) {
			client = ip
		}
		local = local && l
	}
	return client, local
}

// walkChain はプロキシが書き足していった接続元の並び（左が古い）を右端からたどり、
// 本当の接続元とそれがこのマシンかを返す。onMachine は直接の相手が localhost か。
//
//   - **右端はいちばん手前のプロキシが書き足した値で、左側は送り手が好きに書ける。**
//     信頼できる相手が書いた値だけをたどり、信頼できない相手に行き着いたらそこが接続元
//   - このマシンの中を通ってきた間（ここまですべて localhost）は、localhost の値を
//     このマシンのプロキシとして飛ばす。左端まで localhost ならこのマシンからの接続
//   - 一度別のマシンを通ったら、localhost の値は**そのマシンの localhost**なので接続元として止まる
//   - 読めない値（空・`unknown`・`_hidden` など）に当たったら、接続元は分からない（nil）
func walkChain(onMachine bool, entries []string) (net.IP, bool) {
	for i := len(entries) - 1; i >= 0; i-- {
		ip := hostIP(entries[i])
		if ip == nil {
			return nil, false
		}
		if onMachine && ip.IsLoopback() {
			if i == 0 {
				return ip, true
			}
			continue
		}
		onMachine = false
		if i > 0 && isTrustedProxy(ip) {
			continue
		}
		return ip, false
	}
	return nil, false
}

// splitList はカンマ区切りのヘッダ（複数行を含む）を要素に分ける
func splitList(vs []string) []string {
	items := strings.Split(strings.Join(vs, ","), ",")
	for i := range items {
		items[i] = strings.TrimSpace(items[i])
	}
	return items
}

// hostIP は "host:port"・"[v6]:port"・"host"・"v6" から IP を取り出す。
// Forwarded の値のように引用符で囲まれていても読む。IP でなければ nil
// （Forwarded の "unknown" や "_hidden" のような伏せ字も nil）
func hostIP(v string) net.IP {
	v = strings.Trim(strings.TrimSpace(v), `"`)
	if ip := net.ParseIP(v); ip != nil {
		return ip
	}
	if host, _, err := net.SplitHostPort(v); err == nil {
		return net.ParseIP(host)
	}
	if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
		return net.ParseIP(v[1 : len(v)-1])
	}
	return nil
}

// forwardedFor は Forwarded（RFC 7239）の要素 1 つから for= の値を返す。無ければ ""
func forwardedFor(elem string) string {
	for pair := range strings.SplitSeq(elem, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), "for") {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
