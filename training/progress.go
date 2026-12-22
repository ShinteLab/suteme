package training

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sync"
	"time"
)

// 時間のかかる処理（履歴タブの学習・評価タブの評価）の進み具合。
//
// **どちらも 1 回の POST で終わるまで返事をしない**ので、その間は何件終わったのかも、
// あと何秒かかるのかも画面から分からない。画面がリクエストごとに印（job）を付けて送り、
// 処理の間は `GET /api/progress?job=…` を読みに来る。
//
// **印は画面が作る。** 画面を外に開いていると複数の人が同時に使えるので、サーバが
// 「いまの処理」を 1 つだけ持つ形にすると、他の人の進み具合が出てしまう。

// 工程（`progressJob.Phase`）
const (
	// 学習
	phaseExtract = "extract" // 局面ごとに 81マスを切り出す（Done/Total = 局面）
	phaseWait    = "wait"    // 別の学習が学習データを書いている間を待つ
	phaseMerge   = "merge"   // 既存の学習データと合わせて保存し、k-NN を組み直す
	phaseStrip   = "strip"   // 盤の縁の帯（1マス滑りの判定器）を作り直す
	phaseOrient  = "orient"  // 向き照合データ（配布用）を作り直す

	// 評価（この順に進む。leave-one-out を測らないなら load・boards・negative だけ）
	phaseEvalLoad     = "eval-load"     // 画像を読む（局面）
	phaseEvalSamples  = "eval-samples"  // 学習サンプルを切り出す（局面）
	phaseEvalHoldout  = "eval-holdout"  // 1 局面ずつ外した k-NN を作る（局面）
	phaseEvalLook     = "eval-look"     // 似た盤を束ねるために局面どうしで読み合う（組。控えに無いぶんだけ）
	phaseEvalUnseen   = "eval-unseen"   // 1 束ずつ外した k-NN を作る（束）
	phaseEvalBoards   = "eval-boards"   // 局面を測る（局面）
	phaseEvalNegative = "eval-negative" // 盤面が写っていない画像を測る（枚）
)

// progressJob は 1 回の処理の進み具合。**nil でも呼べる**（印を付けずに呼ばれた処理・テスト）
type progressJob struct {
	mu         sync.Mutex
	phase      string
	done       int
	total      int
	started    time.Time // 処理全体の始まり
	phaseStart time.Time // いまの工程の始まり
}

// setPhase は工程を移る。total は数えられる工程なら件数、数えないなら 0
func (j *progressJob) setPhase(phase string, total int) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.phase, j.done, j.total = phase, 0, total
	j.phaseStart = time.Now()
}

// step はいまの工程を 1 つ進める（並列に呼んでよい）
func (j *progressJob) step() {
	if j == nil {
		return
	}
	j.mu.Lock()
	j.done++
	j.mu.Unlock()
}

// progressState は画面に返す形
type progressState struct {
	Phase string `json:"phase"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
	// PhaseElapsed はいまの工程の経過秒。残り時間は画面が Done/Total と合わせて見積もる
	PhaseElapsed float64 `json:"phase_elapsed"`
	// Elapsed は処理全体の経過秒
	Elapsed float64 `json:"elapsed"`
}

func (j *progressJob) snapshot() progressState {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := time.Now()
	return progressState{
		Phase:        j.phase,
		Done:         j.done,
		Total:        j.total,
		PhaseElapsed: now.Sub(j.phaseStart).Seconds(),
		Elapsed:      now.Sub(j.started).Seconds(),
	}
}

var (
	jobsMu sync.Mutex
	jobs   = map[string]*progressJob{}
)

// validJobID は画面が付ける印の形（英数字と - だけ・64 文字まで）。
// 任意の文字列をそのまま map のキーにしない
var validJobID = regexp.MustCompile(`^[0-9A-Za-z-]{1,64}$`)

// startJob は印の付いた処理を登録する。印が無い・形が違うなら nil（追わない）。
// **同じ印がすでに走っていたら追わない**（他の人の処理を上書きしない）
func startJob(id string) (*progressJob, func()) {
	if !validJobID.MatchString(id) {
		return nil, func() {}
	}
	now := time.Now()
	j := &progressJob{started: now, phaseStart: now}
	jobsMu.Lock()
	if _, dup := jobs[id]; dup {
		jobsMu.Unlock()
		return nil, func() {}
	}
	jobs[id] = j
	jobsMu.Unlock()
	return j, func() {
		jobsMu.Lock()
		delete(jobs, id)
		jobsMu.Unlock()
	}
}

// handleProgress: GET /api/progress?job=… 。
// 処理が終わった（または知らない印の）ときは 404。画面は 404 を「もう終わった」と読む
func handleProgress(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	jobsMu.Lock()
	j := jobs[r.URL.Query().Get("job")]
	jobsMu.Unlock()
	if j == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store") // 1 秒ごとに読むので古い値を返させない
	json.NewEncoder(w).Encode(j.snapshot())
}
