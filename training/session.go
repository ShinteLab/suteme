package training

// 解析中の画像（セッション）の出し入れと後始末。
//
// **セッションはサーバのメモリにしか無い**（元画像・エッジ・盤面検出の絵の 3 枚）。
// 以前は足すだけで消さなかったので、画像を読むたびにメモリが増え続けた
// （1280x900 で 1 件あたり約 10MB = 1 画素 4 + 1 + 4 バイト）。そこで:
//
//   - **件数に上限を置く**（`maxSessions`）。超えたら、いちばん長く触られていないものから消す
//   - **長く触られていないものも消す**（`sessionIdleTTL`）。画面を開いたまま入力しかけで
//     放っておくことがあるので短くしない
//   - 「触る」は画像・マスの取得・盤面の指定・認識・保存のどれか（`getSession`）
//   - 掃除は新しいセッションを足すときに行う（`addSession`）。見張りの goroutine は持たない
//     （増えるのは足すときだけなので、そこで抑えれば上限は守られる）
//
// ⚠️ **消えたセッションは戻らない。** 画面の入力（`boardLabels`）はブラウザに残っているが、
// 保存には画像が要るので保存できない。そのときは理由をはっきり返す（`sessionGone`）

import (
	"net/http"
	"time"
)

const (
	// maxSessions はメモリに置いておくセッションの上限（1280x900 で約 300MB）
	maxSessions = 32
	// sessionIdleTTL はこれだけ触られなかったセッションを消す
	sessionIdleTTL = 24 * time.Hour
	// sessionGoneMessage は消えた（か、もともと無い）セッションを使おうとしたときの説明
	sessionGoneMessage = "解析中の画像がサーバに残っていません（長い時間触っていなかったか、ほかの画像をたくさん読み込んだか、" +
		"サーバを再起動したため）。入力タブで画像を読み込み直してください"
)

// sessionNow は今の時刻（テストで差し替える）
var sessionNow = time.Now

// addSession はセッションを足して ID を返す。足す前に古いものを消す（`pruneSessionsLocked`）
func addSession(s *session) string {
	id := newID()
	mu.Lock()
	defer mu.Unlock()
	now := sessionNow()
	pruneSessionsLocked(now, maxSessions-1)
	s.lastUsed = now
	sessions[id] = s
	return id
}

// getSession はセッションを返し、触った時刻を更新する
func getSession(id string) (*session, bool) {
	mu.Lock()
	defer mu.Unlock()
	s, ok := sessions[id]
	if ok {
		s.lastUsed = sessionNow()
	}
	return s, ok
}

// pruneSessionsLocked は sessionIdleTTL を過ぎたものを消し、残りが keep 件を超えていれば
// 触られていない順に消す。mu を持って呼ぶこと
func pruneSessionsLocked(now time.Time, keep int) {
	for id, s := range sessions {
		if now.Sub(s.lastUsed) > sessionIdleTTL {
			delete(sessions, id)
			logger().Info("session expired", "id", id)
		}
	}
	for len(sessions) > keep {
		oldest := ""
		for id, s := range sessions {
			if oldest == "" || s.lastUsed.Before(sessions[oldest].lastUsed) {
				oldest = id
			}
		}
		delete(sessions, oldest)
		logger().Info("session evicted", "id", oldest, "max", maxSessions)
	}
}

// sessionGone は消えたセッションを使おうとしたことを返す（410）。
// **黙って 404 を返さない**（画面からは「保存できない」「盤面の指定に失敗」としか見えない）
func sessionGone(w http.ResponseWriter, id string) {
	logger().Warn("unknown session", "id", id)
	http.Error(w, sessionGoneMessage, http.StatusGone)
}
