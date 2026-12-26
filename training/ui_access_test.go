package training

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 画面を外に開いたとき: 普段の操作は通し、管理の操作（削除・配布用の書き出し・API タブ）は 403
func TestAccessControlUIExternal(t *testing.T) {
	resetSettings(t)
	h := withAccessControl(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	call := func(s APISettings, method, path string) int {
		settingsMu.Lock()
		settings = s
		settingsMu.Unlock()
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = "192.168.1.50:5000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	ui := APISettings{UIExternal: true}
	cases := []struct {
		name   string
		set    APISettings
		method string
		path   string
		want   int
	}{
		{"画面", ui, http.MethodGet, "/", http.StatusTeapot},
		{"共有フロント", ui, http.MethodGet, "/shinte-web/sfen.js", http.StatusTeapot},
		{"履歴の一覧", ui, http.MethodGet, "/api/history", http.StatusTeapot},
		{"解析", ui, http.MethodPost, "/api/analyze", http.StatusTeapot},
		{"保存", ui, http.MethodPost, "/api/savesession", http.StatusTeapot},
		{"学習", ui, http.MethodPost, "/api/trainhistory", http.StatusTeapot},
		{"評価", ui, http.MethodPost, "/api/evaluate", http.StatusTeapot},
		{"見た目の判定", ui, http.MethodPost, "/api/look", http.StatusTeapot},
		{"どこから開いているか", ui, http.MethodGet, "/api/access", http.StatusTeapot},
		// 管理の操作はこのマシンからだけ
		{"局面の削除", ui, http.MethodDelete, "/api/history/0123456789abcdef", http.StatusForbidden},
		{"負例の削除", ui, http.MethodDelete, "/api/negative/0123456789abcdef", http.StatusForbidden},
		{"評価の記録の削除", ui, http.MethodDelete, "/api/evaluations/abc", http.StatusForbidden},
		{"配布用の書き出し", ui, http.MethodPost, "/api/export", http.StatusForbidden},
		{"設定の読み出し（トークンが見える）", ui, http.MethodGet, "/api/settings", http.StatusForbidden},
		{"設定の書き換え", ui, http.MethodPost, "/api/settings", http.StatusForbidden},
		{"ログの置き場所（サーバのパス）", ui, http.MethodGet, "/api/logdir", http.StatusForbidden},
		// API 登録は画面の公開とは別の設定に従う
		{"画面を開いても API 登録は開かない", ui, http.MethodPost, "/api/register", http.StatusNotFound},
		{"画面を開いても status は API の設定に従う", ui, http.MethodGet, "/api/status", http.StatusNotFound},
		// 既定（開いていない）は今までどおり存在を伏せる
		{"開いていなければ画面も伏せる", APISettings{}, http.MethodGet, "/", http.StatusNotFound},
		{"開いていなければ保存も伏せる", APISettings{}, http.MethodPost, "/api/savesession", http.StatusNotFound},
		{"API だけ開いていても画面は伏せる", APISettings{External: true, Enabled: true}, http.MethodGet, "/api/history", http.StatusNotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := call(c.set, c.method, c.path); got != c.want {
				t.Errorf("code = %d, want %d", got, c.want)
			}
		})
	}
}

// 管理の操作を断るときは理由を付ける（黙って 404 にしない。画面は開いているので伏せる意味が無い）
func TestAccessControlUIExternalExplainsAdminOnly(t *testing.T) {
	resetSettings(t)
	settingsMu.Lock()
	settings = APISettings{UIExternal: true}
	settingsMu.Unlock()
	h := withAccessControl(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	r := httptest.NewRequest(http.MethodDelete, "/api/history/0123456789abcdef", nil)
	r.RemoteAddr = "192.168.1.50:5000"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), adminOnlyMessage) {
		t.Errorf("理由が書かれていない: %q", w.Body.String())
	}
}

func TestHandleAccess(t *testing.T) {
	for _, c := range []struct {
		addr string
		want bool
	}{{"127.0.0.1:5000", true}, {"192.168.1.50:5000", false}} {
		r := httptest.NewRequest(http.MethodGet, "/api/access", nil)
		r.RemoteAddr = c.addr
		w := httptest.NewRecorder()
		handleAccess(w, r)
		var resp map[string]bool
		json.Unmarshal(w.Body.Bytes(), &resp)
		if resp["local"] != c.want {
			t.Errorf("%s: local = %v, want %v", c.addr, resp["local"], c.want)
		}
	}
}

// 保存した接続元を履歴に残す（ユーザを作らないので、誰が入力したかの代わり）。上書きでは最後に保存した側になる
func TestSaveSessionRecordsSavedFrom(t *testing.T) {
	chdirTemp(t)
	sess := newTestSession(t)
	save := func(remote, historyID, basedOn string) string {
		body, _ := json.Marshal(map[string]string{
			"session": sess, "sfen": "9/9/9/9/9/9/9/9/9", "history_id": historyID, "based_on": basedOn})
		r := httptest.NewRequest(http.MethodPost, "/api/savesession", strings.NewReader(string(body)))
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		handleSaveSession(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("savesession: status %d (%s)", w.Code, w.Body.String())
		}
		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		id, _ := resp["id"].(string)
		return id
	}
	id := save("127.0.0.1:5000", "", "")
	if got := loadHistory().Entries[0].SavedFrom; got != SavedFromLocal {
		t.Errorf("このマシンから保存したのに SavedFrom = %q", got)
	}
	save("192.168.1.50:5000", id, "9/9/9/9/9/9/9/9/9")
	if got := loadHistory().Entries[0].SavedFrom; got != "192.168.1.50" {
		t.Errorf("外から上書きしたのに SavedFrom = %q（192.168.1.50 のはず）", got)
	}
}
