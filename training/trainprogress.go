package training

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sync"
	"time"
)

// 学習の進み具合（履歴タブ「選択した N 件で学習」）。
//
// **学習は 1 回の POST で終わるまで返事をしない**ので、全件学習の間は
// 何件終わったのかも、あと何秒かかるのかも画面から分からなかった。
// 画面がリクエストごとに印（job）を付けて送り、学習の間は
// `GET /api/trainprogress?job=…` を読みに来る。
//
// **印は画面が作る。** 画面を外に開いていると複数の人が同時に学習できるので
// （`trainMu` で 1 本ずつ通る）、サーバが「いまの学習」を 1 つだけ持つ形にすると
// 他の人の学習の進み具合が出てしまう。

// 工程（`trainJob.Phase`）
const (
	phaseExtract = "extract" // 局面ごとに 81マスを切り出す（Done/Total = 局面）
	phaseWait    = "wait"    // 別の学習が学習データを書いている間を待つ
	phaseMerge   = "merge"   // 既存の学習データと合わせて保存し、k-NN を組み直す
	phaseStrip   = "strip"   // 盤の縁の帯（1マス滑りの判定器）を作り直す
	phaseOrient  = "orient"  // 向き照合データ（配布用）を作り直す
	phaseNN      = "nn"      // NN（比較用）を学習する（Done/Total = エポック）
)

// trainJob は 1 回の学習の進み具合。**nil でも呼べる**（印を付けずに呼ばれた学習・テスト）
type trainJob struct {
	mu         sync.Mutex
	phase      string
	done       int
	total      int
	started    time.Time // 学習全体の始まり
	phaseStart time.Time // いまの工程の始まり
}

// setPhase は工程を移る。total は数えられる工程なら件数、数えないなら 0
func (j *trainJob) setPhase(phase string, total int) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.phase, j.done, j.total = phase, 0, total
	j.phaseStart = time.Now()
}

// step はいまの工程を 1 つ進める（並列に呼んでよい）
func (j *trainJob) step() {
	if j == nil {
		return
	}
	j.mu.Lock()
	j.done++
	j.mu.Unlock()
}

// trainProgress は画面に返す形
type trainProgress struct {
	Phase string `json:"phase"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
	// PhaseElapsed はいまの工程の経過秒。残り時間は画面が Done/Total と合わせて見積もる
	PhaseElapsed float64 `json:"phase_elapsed"`
	// Elapsed は学習全体の経過秒
	Elapsed float64 `json:"elapsed"`
}

func (j *trainJob) snapshot() trainProgress {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := time.Now()
	return trainProgress{
		Phase:        j.phase,
		Done:         j.done,
		Total:        j.total,
		PhaseElapsed: now.Sub(j.phaseStart).Seconds(),
		Elapsed:      now.Sub(j.started).Seconds(),
	}
}

var (
	trainJobsMu sync.Mutex
	trainJobs   = map[string]*trainJob{}
)

// validJobID は画面が付ける印の形（英数字と - だけ・64 文字まで）。
// 任意の文字列をそのまま map のキーにしない
var validJobID = regexp.MustCompile(`^[0-9A-Za-z-]{1,64}$`)

// startTrainJob は印の付いた学習を登録する。印が無い・形が違うなら nil（追わない）。
// **同じ印がすでに走っていたら追わない**（他の人の学習を上書きしない）
func startTrainJob(id string) (*trainJob, func()) {
	if !validJobID.MatchString(id) {
		return nil, func() {}
	}
	now := time.Now()
	j := &trainJob{started: now, phaseStart: now}
	trainJobsMu.Lock()
	if _, dup := trainJobs[id]; dup {
		trainJobsMu.Unlock()
		return nil, func() {}
	}
	trainJobs[id] = j
	trainJobsMu.Unlock()
	return j, func() {
		trainJobsMu.Lock()
		delete(trainJobs, id)
		trainJobsMu.Unlock()
	}
}

// handleTrainProgress: GET /api/trainprogress?job=… 。
// 学習が終わった（または知らない印の）ときは 404。画面は 404 を「もう終わった」と読む
func handleTrainProgress(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	trainJobsMu.Lock()
	j := trainJobs[r.URL.Query().Get("job")]
	trainJobsMu.Unlock()
	if j == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store") // 1 秒ごとに読むので古い値を返させない
	json.NewEncoder(w).Encode(j.snapshot())
}
