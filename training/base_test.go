package training

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNormalizeBase(t *testing.T) {
	ok := map[string]string{
		"": "", "/": "", " ": "",
		"st": "/st", "/st": "/st", "/st/": "/st", "//st//": "/st",
		"/a/b": "/a/b",
	}
	for in, want := range ok {
		got, err := NormalizeBase(in)
		if err != nil || got != want {
			t.Errorf("NormalizeBase(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"/st?x", "/st#x", "/a//b", "/a/../b", "/./a", `\st`, "/s t"} {
		if got, err := NormalizeBase(in); err == nil {
			t.Errorf("NormalizeBase(%q) = %q; want error", in, got)
		}
	}
}

// -base の下に載せたとき、接頭辞を剥がしてから中へ渡すこと・外は 404 にすること
func TestWithBase(t *testing.T) {
	var seen string
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.Path
	})
	h := withBase("/st", inner)
	cases := []struct {
		path string
		code int
		seen string
		loc  string
	}{
		{"/st/", 200, "/", ""},
		{"/st/api/status", 200, "/api/status", ""},
		{"/st/api/history/abc/image", 200, "/api/history/abc/image", ""},
		// 末尾の / が無いと画面の相対 URL が 1 段上を指すので、付けた URL へ送る
		{"/st", 301, "", "/st/"},
		{"/st?x=1", 301, "", "/st/?x=1"},
		{"/api/status", 404, "", ""},
		{"/stx/api/status", 404, "", ""},
	}
	for _, c := range cases {
		seen = ""
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", c.path, nil))
		if rec.Code != c.code || seen != c.seen {
			t.Errorf("%s: code %d seen %q; want %d %q", c.path, rec.Code, seen, c.code, c.seen)
		}
		if c.loc != "" && rec.Header().Get("Location") != c.loc {
			t.Errorf("%s: Location %q; want %q", c.path, rec.Header().Get("Location"), c.loc)
		}
	}
	if withBase("", inner) == nil {
		t.Fatal("base が空なら中をそのまま返す")
	}
}

// アクセス制御は接頭辞を剥がした後のパスで判定する（外から /st/api/register が通ること・
// /st/api/trainhistory が通らないこと）
func TestWithBaseAccessControl(t *testing.T) {
	saved := currentSettings()
	settingsMu.Lock()
	settings = APISettings{Enabled: true, External: true}
	settingsMu.Unlock()
	defer func() {
		settingsMu.Lock()
		settings = saved
		settingsMu.Unlock()
	}()

	h := withBase("/st", withAccessControl(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})))
	for path, want := range map[string]int{
		"/st/api/register":     200,
		"/st/api/trainhistory": 404,
	} {
		req := httptest.NewRequest("POST", path, nil)
		req.RemoteAddr = "192.0.2.1:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("外から %s: %d; want %d", path, rec.Code, want)
		}
	}
}
