package training

import (
	"fmt"
	"net/http"
	"strings"
)

// NormalizeBase はサーバを載せるパスを "/st" の形（先頭に /・末尾に / なし）に揃える。
// 空か "/" ならルート（""）。"st" / "/st/" も "/st" になる。
//
// 画面（static/index.html）は URL を**相対**で書いてある（"api/..." / "./shinte-web/..."）ので、
// ページが base + "/" で開かれていれば、どこに載せても base の下を叩く。
func NormalizeBase(base string) (string, error) {
	b := strings.Trim(strings.TrimSpace(base), "/")
	if b == "" {
		return "", nil
	}
	if strings.ContainsAny(b, "?#\\ ") || strings.Contains(b, "//") {
		return "", fmt.Errorf("-base %q はパスとして使えません（例: /st）", base)
	}
	for seg := range strings.SplitSeq(b, "/") {
		if seg == "." || seg == ".." {
			return "", fmt.Errorf("-base %q に . や .. は使えません", base)
		}
	}
	return "/" + b, nil
}

// withBase は base の下に来たリクエストだけを、接頭辞を剥がして h に渡す。
// base が空なら h をそのまま返す。
//
//   - base + "/" より下 → 剥がして h へ（"/st/api/status" → "/api/status"）
//   - base ちょうど（"/st"）→ base + "/" へリダイレクト。**末尾の / が無いと画面の相対 URL が
//     1 段上（"/api/..."）を指す**ので、そのまま返してはいけない
//   - それ以外 → 404（base の外は持たない）
func withBase(base string, h http.Handler) http.Handler {
	if base == "" {
		return h
	}
	mux := http.NewServeMux()
	mux.Handle(base+"/", http.StripPrefix(base, h))
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		u := base + "/"
		if r.URL.RawQuery != "" {
			u += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, u, http.StatusMovedPermanently)
	})
	return mux
}
