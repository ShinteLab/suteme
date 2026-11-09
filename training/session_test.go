package training

import (
	"bytes"
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// useSessions はテストの間だけセッションを空にし、時刻を差し替えられるようにする
func useSessions(t *testing.T) *time.Time {
	t.Helper()
	mu.Lock()
	saved := sessions
	sessions = make(map[string]*session)
	mu.Unlock()
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	sessionNow = func() time.Time { return now }
	t.Cleanup(func() {
		mu.Lock()
		sessions = saved
		mu.Unlock()
		sessionNow = time.Now
	})
	return &now
}

func sessionCount() int {
	mu.RLock()
	defer mu.RUnlock()
	return len(sessions)
}

func hasSession(id string) bool {
	mu.RLock()
	defer mu.RUnlock()
	_, ok := sessions[id]
	return ok
}

// 件数の上限を超えたら、いちばん長く触られていないものから消す
func TestSessionsKeepAtMostMax(t *testing.T) {
	now := useSessions(t)
	ids := make([]string, maxSessions)
	for i := range ids {
		ids[i] = addSession(&session{})
		*now = now.Add(time.Minute)
	}
	if n := sessionCount(); n != maxSessions {
		t.Fatalf("%d 件（%d 件のはず）", n, maxSessions)
	}
	// いちばん古いものを触っておくと、次に古いものが消える
	if _, ok := getSession(ids[0]); !ok {
		t.Fatal("まだ消えていないはずのセッションが無い")
	}
	*now = now.Add(time.Minute)
	extra := addSession(&session{})

	if n := sessionCount(); n != maxSessions {
		t.Errorf("%d 件（上限 %d 件を超えている）", n, maxSessions)
	}
	if !hasSession(ids[0]) {
		t.Error("触ったばかりのセッションが消えた")
	}
	if hasSession(ids[1]) {
		t.Error("いちばん長く触られていないセッションが残っている")
	}
	if !hasSession(extra) {
		t.Error("足したばかりのセッションが無い")
	}
}

// 長く触られていないものは、新しいセッションを足すときに消す
func TestSessionsExpireWhenIdle(t *testing.T) {
	now := useSessions(t)
	old := addSession(&session{})
	used := addSession(&session{})

	*now = now.Add(sessionIdleTTL - time.Minute)
	getSession(used) // 触れば延びる
	*now = now.Add(2 * time.Minute)
	addSession(&session{})

	if hasSession(old) {
		t.Errorf("%v 触られていないセッションが残っている", sessionIdleTTL+time.Minute)
	}
	if !hasSession(used) {
		t.Error("途中で触ったセッションが消えた")
	}
}

// 消えたセッションを使おうとしたら、理由を付けて断る（黙って 404 にしない）
func TestSessionGoneExplainsWhy(t *testing.T) {
	useSessions(t)
	cases := []struct {
		path string
		body any
		h    http.HandlerFunc
	}{
		{"/api/savesession", map[string]any{"session": "gone", "sfen": "9/9/9/9/9/9/9/9/9"}, handleSaveSession},
		{"/api/setboard", map[string]any{"session": "gone", "x1": 0, "y1": 0, "x2": 100, "y2": 100}, handleSetBoard},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			b, _ := json.Marshal(c.body)
			w := httptest.NewRecorder()
			c.h(w, httptest.NewRequest(http.MethodPost, c.path, bytes.NewReader(b)))
			if w.Code != http.StatusGone {
				t.Errorf("code = %d, want 410", w.Code)
			}
			if !strings.Contains(w.Body.String(), "読み込み直して") {
				t.Errorf("理由が書かれていない: %q", w.Body.String())
			}
		})
	}
}

// 画像の取得でも「触った」ことになる（画面を見ている間に消さない）
func TestSessionImageRequestTouches(t *testing.T) {
	now := useSessions(t)
	id := addSession(&session{Original: image.NewRGBA(image.Rect(0, 0, 4, 4))})
	*now = now.Add(time.Hour)

	w := httptest.NewRecorder()
	handleImage(w, httptest.NewRequest(http.MethodGet, "/api/images/"+id+"/original", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d", w.Code)
	}
	mu.RLock()
	got := sessions[id].lastUsed
	mu.RUnlock()
	if !got.Equal(*now) {
		t.Errorf("lastUsed = %v, want %v", got, *now)
	}
}
