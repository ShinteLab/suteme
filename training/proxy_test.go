package training

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// useTrustedProxies はテストの間だけ信頼するプロキシを差し替える
func useTrustedProxies(t *testing.T, list ...string) {
	t.Helper()
	nets, err := ParseTrustedProxies(list)
	if err != nil {
		t.Fatal(err)
	}
	setTrustedProxies(nets)
	t.Cleanup(func() { setTrustedProxies(nil) })
}

func TestParseTrustedProxies(t *testing.T) {
	nets, err := ParseTrustedProxies([]string{" 10.0.0.5 ", "", "192.168.0.0/24", "2001:db8::1", "[2001:db8::2]", "fd00::/8"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"10.0.0.5/32", "192.168.0.0/24", "2001:db8::1/128", "2001:db8::2/128", "fd00::/8"}
	if len(nets) != len(want) {
		t.Fatalf("got %v, want %v", nets, want)
	}
	for i, n := range nets {
		if n.String() != want[i] {
			t.Errorf("nets[%d] = %s, want %s", i, n, want[i])
		}
	}
	// localhost は常に信頼するので書けない。読めないものも断る
	for _, bad := range []string{"127.0.0.1", "::1", "127.0.0.0/8", "localhost", "10.0.0.0/33", "garbage"} {
		if _, err := ParseTrustedProxies([]string{bad}); err == nil {
			t.Errorf("%q を受け付けた", bad)
		}
	}
	if nets, err := ParseTrustedProxies([]string{""}); err != nil || len(nets) != 0 {
		t.Errorf("空の指定 = %v, %v（無しになるはず）", nets, err)
	}
}

// 信頼するプロキシは接続元を割り出すのにだけ使う。ローカルの範囲は広げない
func TestRequestClientTrustedProxy(t *testing.T) {
	cases := []struct {
		name    string
		trusted []string
		addr    string
		xff     string
		client  string // "" なら分からない
		local   bool
	}{
		{"信頼するプロキシが書いた接続元を読む", []string{"10.0.0.5"}, "10.0.0.5:80", "203.0.113.5", "203.0.113.5", false},
		{"CIDR で信頼する", []string{"10.0.0.0/24"}, "10.0.0.7:80", "203.0.113.5", "203.0.113.5", false},
		{"別のマシンのプロキシの 127.0.0.1 はそのマシン自身（ローカルではない）", []string{"10.0.0.5"}, "10.0.0.5:80", "127.0.0.1", "127.0.0.1", false},
		{"信頼しない相手のヘッダは見ない", []string{"10.0.0.5"}, "10.0.0.9:80", "127.0.0.1", "10.0.0.9", false},
		{"ヘッダが無ければプロキシ自身が接続元", []string{"10.0.0.5"}, "10.0.0.5:80", "", "10.0.0.5", false},
		{"送り手が左に書いた 127.0.0.1 は右端の値に負ける", []string{"10.0.0.5"}, "10.0.0.5:80", "127.0.0.1, 203.0.113.5", "203.0.113.5", false},
		{"localhost のプロキシの先の信頼するプロキシをたどる", []string{"10.0.0.5"}, "127.0.0.1:80", "203.0.113.5, 10.0.0.5", "203.0.113.5", false},
		{"信頼しないプロキシに行き着いたらそこで止まる", []string{"10.0.0.5"}, "127.0.0.1:80", "203.0.113.5, 10.0.0.6", "10.0.0.6", false},
		{"信頼するプロキシが無ければ localhost の次で止まる", nil, "127.0.0.1:80", "203.0.113.5, 10.0.0.5", "10.0.0.5", false},
		{"このマシンの中のプロキシを重ねてもローカル", nil, "127.0.0.1:80", "127.0.0.1, ::1", "127.0.0.1", true},
		{"別のマシンを通った先の 127.0.0.1 はローカルではない", []string{"10.0.0.5"}, "127.0.0.1:80", "127.0.0.1, 10.0.0.5", "127.0.0.1", false},
		{"全部を信頼しても localhost はプロキシとして飛ばさない", []string{"0.0.0.0/0", "::/0"}, "127.0.0.1:80", "127.0.0.1, 10.0.0.5", "127.0.0.1", false},
		{"全部を信頼しても左端は接続元として残る", []string{"0.0.0.0/0"}, "10.0.0.5:80", "10.0.0.6, 10.0.0.7", "10.0.0.6", false},
		{"読めない値に当たったら分からない", []string{"10.0.0.5"}, "10.0.0.5:80", "unknown", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			useTrustedProxies(t, c.trusted...)
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = c.addr
			if c.xff != "" {
				r.Header.Set("X-Forwarded-For", c.xff)
			}
			ip, local := requestClient(r)
			got := ""
			if ip != nil {
				got = ip.String()
			}
			if want := net.ParseIP(c.client); (want == nil) != (ip == nil) || (ip != nil && !ip.Equal(want)) {
				t.Errorf("client = %q, want %q", got, c.client)
			}
			if local != c.local {
				t.Errorf("local = %v, want %v", local, c.local)
			}
		})
	}
}

// Forwarded・X-Real-IP も信頼するプロキシから来たときだけ読む
func TestRequestClientTrustedProxyOtherHeaders(t *testing.T) {
	useTrustedProxies(t, "10.0.0.5")
	get := func(addr, key, val string) (string, bool) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = addr
		r.Header.Set(key, val)
		ip, local := requestClient(r)
		return ip.String(), local
	}
	if got, local := get("10.0.0.5:80", "Forwarded", "for=203.0.113.5, for=10.0.0.5"); got != "203.0.113.5" || local {
		t.Errorf("Forwarded = %s, %v", got, local)
	}
	if got, local := get("10.0.0.5:80", "X-Real-IP", "203.0.113.5"); got != "203.0.113.5" || local {
		t.Errorf("X-Real-IP = %s, %v", got, local)
	}
	if got, _ := get("10.0.0.9:80", "X-Real-IP", "203.0.113.5"); got != "10.0.0.9" {
		t.Errorf("信頼しない相手の X-Real-IP を読んだ: %s", got)
	}
}

// 信頼するプロキシを通ってきた相手には、ローカル限定の操作を開かない
func TestAccessControlThroughTrustedProxy(t *testing.T) {
	resetSettings(t)
	useTrustedProxies(t, "10.0.0.5")
	h := withAccessControl(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	for _, xff := range []string{"127.0.0.1", "203.0.113.5", ""} {
		r := httptest.NewRequest(http.MethodPost, "/api/trainhistory", nil)
		r.RemoteAddr = "10.0.0.5:80"
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("X-Forwarded-For %q: code = %d, want 404", xff, w.Code)
		}
	}
}

func TestClientString(t *testing.T) {
	useTrustedProxies(t, "10.0.0.5")
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.5:80"
	r.Header.Set("X-Forwarded-For", "203.0.113.5")
	if got := clientString(r); got != "203.0.113.5" {
		t.Errorf("clientString = %q", got)
	}
	r.Header.Set("X-Forwarded-For", "unknown")
	if got := clientString(r); got != "unknown" {
		t.Errorf("clientString = %q, want unknown", got)
	}
}
