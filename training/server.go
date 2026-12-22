package training

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	_ "image/png"
	"io/fs"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ShinteLab/core/sfen"
	shinteweb "github.com/ShinteLab/core/web"
	"github.com/ShinteLab/suteme"
	"github.com/ShinteLab/suteme/internal/classify"
	"github.com/ShinteLab/suteme/internal/detect"
	"github.com/ShinteLab/suteme/internal/imaging"
	"github.com/ShinteLab/suteme/internal/recognize"
	"github.com/ShinteLab/suteme/internal/region"
)

//go:embed static
var static embed.FS

type session struct {
	Original image.Image
	Result   *analyzeResult
	BoardImg *image.RGBA
	// BoundsBy は今の盤面座標を**誰が決めたか**（detect / manual / 空＝不明）。
	// 保存時にそのまま履歴へ移す。**画面から送られた値を保存時に受け取る形に
	// しないこと**（保存の直前に人が引き直しても追随しないため）
	BoundsBy string
	// lastUsed は最後に触った時刻（mu で守る）。古いものから消す（session.go）
	lastUsed time.Time
}

const (
	dataDir     = "data"
	historyFile = "data/history.json"
)

// BoardBounds は盤面の外枠。**json タグを外さないこと。**
// タグが無いと `{"X1":296,...}` と大文字で出るが、画面側は
// `/api/setboard` の返す `bounds` と同じ小文字で読む。食い違うと
// 履歴からの再入力で座標が undefined → null → 0 になり、
// **(0,0)-(0,0) の盤面が設定されて格子と 81 マスの画像が消える**。
// 読み込みは大文字小文字を区別しないので、既存の history.json もそのまま読める。
type BoardBounds struct {
	X1 int `json:"x1"`
	Y1 int `json:"y1"`
	X2 int `json:"x2"`
	Y2 int `json:"y2"`
}

// 局面の出所。空文字（既存エントリ）は UI からの保存とみなす
const (
	SourceUI  = "ui"
	SourceAPI = "api"
)

// 盤面座標の出どころ。**空文字は「不明」であって「自動検出」ではない。**
// 既存エントリと、出どころを名乗らずに /api/register へ送られたものが該当する。
// 分からないものを分かった風に出すと、検出の成績を読むときに騙される
// （評価タブが出所ごとに集計を分けているのと同じ理由）
const (
	BoundsByDetect = "detect" // 自動検出をそのまま採用した
	BoundsByManual = "manual" // 人が引いた（ドラッグ / 座標入力）
)

// normalizeBoundsBy は知らない値を「不明」に倒す
func normalizeBoundsBy(v string) string {
	switch v {
	case BoundsByDetect, BoundsByManual:
		return v
	}
	return ""
}

type HistoryEntry struct {
	ID          string       `json:"id"`
	CreatedAt   string       `json:"created_at"`
	SFEN        string       `json:"sfen"`
	BoardBounds *BoardBounds `json:"board_bounds,omitempty"`
	// BoundsBy は BoardBounds を**誰が決めたか**（"detect" / "manual"）。
	// 空は不明（既存エントリ・出どころを名乗らない API 登録）。
	//
	// **座標があることと、人が引いたことは別**。自動検出をそのまま保存した
	// 局面の座標は検出器自身の出力なので、突き合わせても同じ結果が出るだけ
	// （評価タブの `EvalDetect.Exact` はこれを px 単位の一致で代用していた）。
	// 再入力したときに「保存済みの座標」としか出せなかったのもこれが無いため
	BoundsBy string `json:"bounds_by,omitempty"`
	// Source は登録経路（"ui" / "api"）。空は UI（既存エントリ）
	Source string `json:"source,omitempty"`
	// Verified は人が解析タブで内容を見たか。**画像と SFEN の対応は機械には
	// 検証できない**ので、API 経由で入ったものは false で入り、学習の対象に
	// しない。解析タブから保存し直すと true になる
	Verified bool `json:"verified,omitempty"`
	// Hash は登録された画像そのもののハッシュ。API のリトライで同じ局面が
	// 増えないようにするためだけに使う
	Hash string `json:"hash,omitempty"`
	// Look は**以前に人が付けた「盤の見た目」の名前**（2026-08 までの 83 局面だけ）。
	//
	// 今は付ける画面が無い。見た目は機械が局面どうしの助け合いで束ねる（lookgroup.go）が、
	// 付いている名前はそこで 2 つに使う: 束ねるしきい値の校正と、同じ名前の局面を
	// 同じ束にまとめること。**消さないこと**（保存し直しても引き継ぐ）
	Look string `json:"look,omitempty"`
	// SavedFrom は**最後に保存した接続元**（このマシンなら "local"、外ならその IP。`savedFrom`）。
	// ユーザ（アカウント）を作らないので、誤った入力を辿るときの代わりの手掛かり。
	// API 登録なら送り手の接続元。空ならこの欄ができる前（2026-11-09）に保存したもの
	SavedFrom string `json:"saved_from,omitempty"`
}

// IsVerified は学習に使ってよいエントリかを返す。
// Source を持たない既存エントリは UI で作られたものなので確認済みとみなす
func (e HistoryEntry) IsVerified() bool {
	return e.Source != SourceAPI || e.Verified
}

type HistoryData struct {
	Entries []HistoryEntry `json:"entries"`
}

func loadHistory() *HistoryData {
	f, err := os.Open(historyFile)
	if err != nil {
		return &HistoryData{Entries: []HistoryEntry{}}
	}
	defer f.Close()
	var h HistoryData
	json.NewDecoder(f).Decode(&h)
	if h.Entries == nil {
		h.Entries = []HistoryEntry{}
	}
	return &h
}

// saveHistoryFile は履歴を書き出す。
// 一時ファイル + rename にしてあるのは、書き込み中に落ちたときに
// 履歴が全損しないようにするため（API で書き込み頻度が上がる）
func saveHistoryFile(h *HistoryData) {
	os.MkdirAll(dataDir, 0755)
	if err := writeJSONFile(historyFile, h); err != nil {
		logger().Error("saveHistory", "err", err)
	}
}

var (
	sessions = make(map[string]*session)
	mu       sync.RWMutex
	model    *recognize.Model
	knn      *recognize.KNN
	// nnStale: 学習データを更新したのに gobrain NN を学習し直していない状態。
	// 比較用 SFEN（sfen_nn）が古いモデルの出力であることを画面に出すために持つ
	nnStale bool
	// 入力ベクトルの表現を変えたらファイル名の版を上げる。MergeSamples は
	// 入力の内容でマージするので、表現の違うサンプルを同じファイルに混ぜると
	// 古いものが消えずに残り続ける。
	// （v4 は float32 精度 + バイナリ、v3 は面積平均リサイズ + JSON、
	//   v2 は最近傍リサイズ。旧 training_data.json は空マスが歩として
	//   混入しているため使用しない）
	// **v3 の JSON は内容としては v4 と同じなので読み込みだけ受け付ける**
	// （loadExistingTrainingData）。書き出しは常に dataFile。
	dataFile  = recognize.DefaultDataFile
	modelFile = recognize.DefaultModelFile
	// stripFile は盤の縁の帯の教師データ。**駒種の学習データとは別**
	stripFile = detect.DefaultStripFile
	// orientFile は向きの回転照合だけを担う間引きデータ（配布用。training/orient.go）
	orientFile = recognize.DefaultOrientFile
	modelLock  sync.RWMutex
	historyMu  sync.RWMutex
	// trainMu は学習データ（training_data・帯・向き照合）の読み込み → マージ → 保存を 1 本ずつ通す。
	// 配布用の書き出しもこれを持つ（作り直している途中の組み合わせを書き出さない）
	trainMu sync.Mutex
	// nnMu は NN の学習を 1 本だけにする（数分〜数十分かかるので trainMu とは分ける）
	nnMu sync.Mutex
	// dataGen は学習データを保存した回数（modelLock で守る）。NN の学習中に学習データが
	// 更新されたかを見て、できたモデルが古いかを決める
	dataGen uint64
)

// Serve はラベリング・学習用のWebサーバを起動する
// 起動時にカレントディレクトリの学習データ（recognize.DefaultDataFile）と
// NN モデル（recognize.DefaultModelFile）を自動ロードする。
// **ファイル名を直に書かないこと**（版が上がると嘘になる）
//
// 全インターフェースで "/" に載せる。待ち受けるアドレスや置き場所を選ぶなら ServeWith。
func Serve(port string) error {
	return ServeWith(ServeOptions{Addr: ":" + port})
}

// ServeOptions は ServeWith の設定
type ServeOptions struct {
	// Addr は待ち受けるアドレス（"host:port"。host が空なら全インターフェース）。
	// リバースプロキシの裏に置くときは "localhost:8080" のようにループバックだけで待ち受ける。
	Addr string
	// Base はサーバを載せるパス（"/st" なら http://host:port/st/ で動く。空か "/" ならルート）。
	// **プロキシは接頭辞を付けたまま転送すること**（剥がして転送するならここは空にする）
	Base string
	// TrustedProxies は信頼する（別のマシンの）プロキシ（IP か CIDR）。そこから来たリクエストは
	// ヘッダ（X-Forwarded-For など）をたどって本当の接続元を割り出す。**ローカルの範囲は広げない**
	// （proxy.go）。localhost は常に信頼するので書かない（書くとエラー）
	TrustedProxies []string
	// LogDir はログファイルの置き場所（絶対パス）。API タブに出すだけで、ログの設定は持たない
	// （出力先を決めるのは起動する側。親の AGENTS.md）。空ならファイルに書いていない
	LogDir string
}

// ServeWith は Serve と同じサーバを、待ち受けるアドレスと置き場所を選んで起動する。
//
// プロキシ経由のリクエストは接続元がプロキシになるので、アクセス制御（withAccessControl）は
// **プロキシのヘッダ（X-Forwarded-For / Forwarded / X-Real-IP）をたどった本当の接続元**で判定する
// （isLocal。proxy.go）。ヘッダを信じるのは直接の相手が localhost か TrustedProxies のときだけ。
// このマシンから見ている人だけがローカルで、他のマシンからは外部
// （/api/status と /api/register だけ。APIタブの外部公開とトークンに従う）になる。
// ⚠️ **プロキシがどのヘッダも付けなければ見分けられず、localhost のプロキシを通った全員がローカルになる。**
// nginx は既定で付けないので proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for; を書くこと
func ServeWith(o ServeOptions) error {
	addr := o.Addr
	base, err := NormalizeBase(o.Base)
	if err != nil {
		return err
	}
	// 学習データを読む前に確かめる（数秒待たせてから止めない）
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("待ち受けるアドレス %q が不正です: %w", addr, err)
	}
	proxies, err := ParseTrustedProxies(o.TrustedProxies)
	if err != nil {
		return err
	}
	setTrustedProxies(proxies)
	logDir = o.LogDir
	if len(proxies) > 0 {
		logger().Info("trusted proxies", "nets", fmt.Sprint(proxies))
	}
	v := currentVersion()
	logger().Info("suteme", "version", v.Version, "commit", v.Commit, "modified", v.Modified)
	loadSettings()
	// 学習データがあれば k-NN を構築（学習処理は不要）
	data, dataPath := loadExistingTrainingData()
	if data != nil {
		if kn := recognize.NewKNN(data.Samples); kn != nil {
			knn = kn
			logger().Info("Built k-NN", "samples", kn.Len(), "file", dataPath)
		}
	}
	// 盤の縁の帯の判定器（1マス滑りの補正）。無ければ補正しないだけ
	if ss, err := detect.LoadStripData(stripFile); err == nil {
		if j := detect.NewStripJudge(ss); j != nil {
			detect.SetStripJudge(j)
			logger().Info("Loaded strip judge", "file", stripFile, "strips", j.Samples())
		}
	}
	// **帯を裏で温めておく。** 学習のたびに帯データを全局面から作り直すが、
	// 局面ごとに覚えてある（`cachedStripSamples`）ので 2 回目からは速い。
	// その「1 回目」を起動直後に済ませておけば、人が学習を押したときには
	// 選んだ局面のぶんしか走らない。**待たせない**ようにバックグラウンドで回す
	// （まだ温まっていなければ、学習がその場で計算するだけ）
	go warmStripCache()

	// 起動時に保存済みモデルを読み込む
	if m, err := recognize.LoadModel(modelFile); err == nil {
		model = m
		// NN は既定では学習し直さないので、前回の起動より前に置き去りになっている
		// ことがある。学習データより古ければ比較用 SFEN に断りを出す
		nnStale = olderThan(modelFile, dataPath)
		logger().Info("Loaded model", "file", modelFile, "stale", nnStale)
	}

	mux := http.NewServeMux()
	staticFS, _ := fs.Sub(static, "static")
	mux.Handle("/", http.FileServer(http.FS(staticFS)))
	// 共有フロント資産(<shogi-board> と SFEN/USI ロジック)を配信する。
	// これにより UI 側の SFEN 処理を @shinte/web (core/web) に一本化する。
	mux.Handle("/shinte-web/", http.StripPrefix("/shinte-web/", http.FileServer(http.FS(shinteweb.Assets))))
	mux.HandleFunc("/api/analyze", handleAnalyze)
	mux.HandleFunc("/api/images/", handleImage)
	mux.HandleFunc("/api/cells/", handleCell)
	mux.HandleFunc("/api/history", handleHistory)
	mux.HandleFunc("/api/history/", handleHistoryItem)
	mux.HandleFunc("/api/savesession", handleSaveSession)
	mux.HandleFunc("/api/setboard", handleSetBoard)
	mux.HandleFunc("/api/trainhistory", handleTrainHistory)
	mux.HandleFunc("/api/trainprogress", handleTrainProgress)
	mux.HandleFunc("/api/export", handleExport)
	mux.HandleFunc("/api/recognize", handleRecognize)
	mux.HandleFunc("/api/handcheck", handleHandCheck)
	mux.HandleFunc("/api/evaluate", handleEvaluate)
	mux.HandleFunc("/api/evaluations", handleEvaluations)
	mux.HandleFunc("/api/evaluations/", handleEvaluations)
	mux.HandleFunc("/api/negative", handleNegatives)
	mux.HandleFunc("/api/negative/", handleNegativeItem)
	mux.HandleFunc("/api/status", handleStatus)
	mux.HandleFunc("/api/settings", handleSettings)
	mux.HandleFunc("/api/register", handleRegister)
	mux.HandleFunc("/api/version", handleVersion)
	mux.HandleFunc("/api/access", handleAccess)
	mux.HandleFunc("/api/logdir", handleLogDir)

	// 既定（Serve）ではリスナを全インターフェースで張り、外部公開のオン/オフは
	// リクエストごとに判定する（トグルが再起動なしで即時に効く）。
	// ループバックだけで張ると、外から直接は届かない（外部公開のトグルが効くのはプロキシ経由の相手だけ）
	if host == "" {
		host = "localhost"
	}
	fmt.Printf("http://%s%s/\n", net.JoinHostPort(host, port), base)
	if s := currentSettings(); s.External {
		logger().Info(fmt.Sprintf("外部公開: 有効 / 登録受付: %v / トークン: %v", s.Enabled, s.Token != ""))
	}
	srv := &http.Server{
		Addr: addr,
		// アクセス制御は接頭辞を剥がした後に掛ける（externalAllowed はルートからのパスで見る）
		Handler:           withBase(base, withAccessControl(mux)),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return srv.ListenAndServe()
}

// loadExistingTrainingData は既存の学習データを読む。dataFile（v4）が無ければ
// 旧版（v3 の JSON）を探す。**書き出しは常に dataFile なので、一度学習すれば移る。**
// 見つからなければ nil を返す。戻り値の 2 つ目は読み込み元のパス
func loadExistingTrainingData() (*recognize.TrainingData, string) {
	for _, path := range append([]string{dataFile}, recognize.LegacyDataFiles...) {
		data, err := recognize.LoadTrainingData(path)
		if err != nil {
			if !os.IsNotExist(err) {
				logger().Error("学習データが読めません", "file", path, "err", err)
			}
			continue
		}
		return data, path
	}
	return nil, ""
}

// olderThan は a の更新時刻が b より古いかを返す。どちらかが読めなければ false
func olderThan(a, b string) bool {
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	if err != nil {
		return false
	}
	return fa.ModTime().Before(fb.ModTime())
}

// currentPredictor は使用する推論器を返す（k-NN 優先、なければ gobrain NN）
// どちらも無い場合は nil
func currentPredictor() recognize.Predictor {
	modelLock.RLock()
	defer modelLock.RUnlock()
	if knn != nil {
		return knn
	}
	if model != nil {
		return model
	}
	return nil
}

// predictCells は全マスの「空/手前/奥」と駒種候補を **1 回の判断から** 返す。
// 盤面未検出なら両方 nil、推論器が無ければ候補だけ nil（色分けは返す）。
//
// **色分け（categories）を `classify.ClassifyBoard` で別に作ってはいけない。**
// あちらは画像処理だけの一次判定で、**向きを回転照合で決め直さないし、
// 推論器の空クラスによる覆しも通らない**。同じレスポンスに載る候補
// （suggestions）や保存される SFEN と食い違うので、画面では
// 「学習させたのに色（空・向き）が外れたまま」に見える。
// 実測（直近8局面 648マス）: 向きの反転が **113 件** 対 最終 SFEN の 0 件、
// 空→駒 5 件 対 0 件。_docs/recognize.md「空/先手/後手 を出すところは必ず
// `BoardOrient.Classify` を通すこと」はこの食い違いのこと。
func predictCells(s *session) (*[9][9]int, *[9][9]map[string]interface{}) {
	if s == nil || s.Result == nil || s.Result.Board == nil {
		return nil, nil
	}
	m := currentPredictor()
	if m == nil {
		return classifyCellsOnly(s), nil
	}
	br := s.Result.Board
	// **認識そのもの（`suteme.Recognize`）のマスごとの記録から作る。**
	// 以前はここで 81マスを 1 マスずつ読み、`ClassifyAt` のあとに `Predict` を
	// 呼び直していた（駒サンプルを 2 回走査する）。学習データ全件（約 10 万
	// サンプル）では 1 回 1.8 秒かかり、再入力はこれを 3 回通るので約 6 秒待たせていた。
	// `Recognize` は 81マスを並列に読み、向きと駒種を 1 回の走査で求める。
	// **答えは同じ**（`TestPredictCellsMatchesSequential`）。保存される SFEN と同じ
	// 判断から出ることも、別の経路で組み直すより確かになる。
	// WithRegion は検証も SnapToGrid も挟まない（座標はここまでで決まっている）
	r, err := suteme.Recognize(s.Original, suteme.WithRegion(br),
		suteme.WithPredictor(m), suteme.WithLenient())
	if err != nil || r == nil || r.Debug == nil || len(r.Debug.Cells) != 81 {
		return classifyCellsOnly(s), nil
	}
	var cats [9][9]int
	var grid [9][9]map[string]interface{}
	for _, c := range r.Debug.Cells {
		row, col := c.Row, c.Col
		// 切り出せないマス（盤が画像の外へ出ている）は分類も推論もしない。
		// `Recognize` の記録には「切り出せなかった」の印が無いので、ここで確かめる
		if br.ExtractCell(s.Original, row, col) == nil {
			continue
		}
		cats[row][col] = int(c.Category)
		if c.Category == classify.CellEmpty {
			grid[row][col] = map[string]interface{}{"label": recognize.EmptyLabel, "confidence": 95}
			continue
		}
		// 推論器が空と言うなら分類より優先する（RecognizeBoard と同じ判断）。
		// **色分けも一緒に覆す。** 覆さないと「空と書いてあるのに赤いマス」になる
		if c.Class == recognize.ClassEmpty {
			cats[row][col] = int(classify.CellEmpty)
			grid[row][col] = map[string]interface{}{
				"label":      recognize.EmptyLabel,
				"confidence": int(c.Confidence * 100),
			}
			continue
		}
		grid[row][col] = map[string]interface{}{
			"label":      c.Piece,
			"confidence": int(c.Confidence * 100),
		}
	}
	return &cats, &grid
}

// classifyCellsOnly は推論器が無いときの色分け（空/手前/奥）だけを返す。
// 駒種を推論しないので速く、並列にする必要は無い
func classifyCellsOnly(s *session) *[9][9]int {
	var cats [9][9]int
	bc := region.BoardColor(s.Original, s.Result.Board)
	bo := recognize.NewBoardOrient(s.Original, s.Result.Board, bc)
	for row := 0; row < 9; row++ {
		for col := 0; col < 9; col++ {
			cell := s.Result.Board.ExtractCell(s.Original, row, col)
			if cell == nil {
				continue
			}
			cat, _ := bo.ClassifyAt(row, col, cell, bc, nil)
			cats[row][col] = int(cat)
		}
	}
	return &cats
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func handleAnalyze(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	r.ParseMultipartForm(32 << 20)
	file, _, err := r.FormFile("image")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer file.Close()

	img, _, err := image.Decode(file)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	result := analyze(img)
	boardImg := result.drawBoard(img)

	sess := &session{
		Original: img,
		Result:   result,
		BoardImg: boardImg,
		BoundsBy: BoundsByDetect,
	}
	id := addSession(sess)

	hasBoard := result.Board != nil
	confidence := 0.0
	if hasBoard {
		confidence = detect.ValidateBoard(img, result.Board)
	}

	logger().Info("session", "id", id, "board", hasBoard, "confidence", fmt.Sprintf("%.0f%%", confidence*100))

	resp := map[string]interface{}{
		"id":         id,
		"board":      hasBoard && confidence >= 0.5,
		"confidence": int(confidence * 100),
	}
	// **棄却した候補の座標も返す。** 解析タブの「盤面の指定」がこれを座標欄に
	// 入れるので、外した検出を人が数px 直すだけで済む（評価タブが棄却された
	// 候補の位置を残しているのと同じ理由）
	if hasBoard {
		b := result.Board.Bounds
		resp["bounds"] = map[string]int{
			"x": b.Min.X, "y": b.Min.Y,
			"w": b.Dx(), "h": b.Dy(),
		}
	}
	if hasBoard && confidence >= 0.5 {
		// 色分けと駒種候補は同じ判断から出す（predictCells のコメント参照）
		mu.RLock()
		cats, sug := predictCells(sess)
		mu.RUnlock()
		if cats != nil {
			resp["categories"] = cats
		}
		if sug != nil {
			resp["suggestions"] = sug
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// setSessionImageCache はセッション画像（元画像・エッジ・盤面検出・マス）の
// キャッシュ方針を決める。**no-cache にしてはいけない。**
// URL には画面側が付ける ?<時刻> が入っていて、盤面を指定し直せば
// 別の URL になる＝同じ URL の中身は変わらない。にもかかわらず no-cache だと
// 検証子（ETag / Last-Modified）が無いぶん毎回まるごと取り直しになり、
// ブラウザが画像を捨てて描き直すたびに 84 枚（元画像 3 + マス 81）の
// PNG を再エンコードして返すことになる。取り直しが 1 枚でもこけると
// **表示済みの盤面検出の枠やマスの写真が黙って消える**。
func setSessionImageCache(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
}

func handleImage(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/images/"), "/")
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}

	id, typ := parts[0], parts[1]

	s, ok := getSession(id)
	if !ok {
		// 表示済みの画像が消えるときの原因はここ（セッションが無い＝
		// サーバを再起動した・古いので消した等。session.go）。黙って 404 を返すと
		// 画面からは「解析が消えた」としか見えないのでログに残す
		// （画像は <img> が読むので 404 のまま。説明は画面の imageFailed が出す）
		logger().Warn("image: unknown session", "id", id, "type", typ)
		http.NotFound(w, r)
		return
	}

	var img image.Image
	switch typ {
	case "original":
		img = s.Original
	case "edges":
		img = s.Result.Edges
	case "board":
		img = s.BoardImg
	default:
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "image/png")
	setSessionImageCache(w)
	png.Encode(w, img)
}

func handleCell(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/cells/"), "/")
	if len(parts) != 3 {
		http.NotFound(w, r)
		return
	}

	id := parts[0]
	row, err1 := strconv.Atoi(parts[1])
	col, err2 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || row < 0 || row > 8 || col < 0 || col > 8 {
		http.NotFound(w, r)
		return
	}

	s, ok := getSession(id)
	if !ok || s.Result.Board == nil {
		logger().Warn("cell: unknown session", "id", id, "row", row, "col", col)
		http.NotFound(w, r)
		return
	}

	cell := s.Result.Board.ExtractCell(s.Original, row, col)
	if cell == nil {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "image/png")
	setSessionImageCache(w)
	png.Encode(w, cell)
}

func handleHistory(w http.ResponseWriter, r *http.Request) {
	historyMu.RLock()
	h := loadHistory()
	historyMu.RUnlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(h)
}

// handleHistoryItem: /api/history/{id}/image で画像取得、
// /api/history/{id}/thumb で一覧用のサムネイル取得、
// /api/history/{id} への DELETE で履歴（画像 + エントリ）を削除する
func handleHistoryItem(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/history/")
	id, kind := rest, ""
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		id, kind = rest[:i], rest[i+1:]
	}
	if !validID(id) {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodDelete {
		handleHistoryDelete(w, r, id)
		return
	}

	path := filepath.Join(dataDir, id+".png")
	if kind == "thumb" {
		// 作れなければ元画像に落とす（重いだけで、表示はされる）
		if t := historyThumb(id); t != "" {
			path = t
		}
	}
	serveImageFile(w, r, path)
}

// serveImageFile は PNG を返す。**検証子（ETag）を必ず付けること。**
//
// 上書き保存で同じ URL の中身が差し替わるので長期キャッシュにはできないが、
// 検証子が無いと `no-cache` は**毎回まるごと取り直し**になる。履歴タブは
// 一度に 155 枚の画像を並べるので、ここが素通しだとタブを開くたびに
// 全部が再転送・再デコードされる。ETag があれば変わっていない画像は
// 304（本文なし）で済む。
func serveImageFile(w http.ResponseWriter, r *http.Request, path string) {
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", fmt.Sprintf(`"%x-%x"`, st.ModTime().UnixNano(), st.Size()))
	// http.ServeContent が If-None-Match / If-Modified-Since を見て 304 を返す
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// validID は履歴 ID（newID の 16 桁 hex）としてパスに使ってよい文字列かを返す。
// ディレクトリを抜ける文字列で data/ 配下のファイルを触らせないための最低限の検査
func validID(id string) bool {
	if id == "" {
		return false
	}
	for _, ch := range id {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}
	return true
}

// handleHistoryDelete は履歴エントリと保存画像を削除する
func handleHistoryDelete(w http.ResponseWriter, r *http.Request, id string) {
	historyMu.Lock()
	h := loadHistory()
	found := false
	kept := h.Entries[:0]
	for _, e := range h.Entries {
		if e.ID == id {
			found = true
			continue
		}
		kept = append(kept, e)
	}
	if found {
		h.Entries = kept
		saveHistoryFile(h)
		os.Remove(filepath.Join(dataDir, id+".png"))
		removeThumb(id)
	}
	historyMu.Unlock()

	if !found {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok", "id": id})
}

func handleSaveSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Session string `json:"session"`
		SFEN    string `json:"sfen"`
		// HistoryID があればその履歴を上書きする。保存し直すたびに
		// 同じ画像の局面が増えないようにするため（空なら新規保存）
		HistoryID string `json:"history_id"`
		// BasedOn は画面がこの保存を始めたときに読み込んでいた盤面（SFEN の第1欄）。
		// **入力済みの局面を上書きするなら、画面はその入力を見ていたと名乗ること。**
		// 名乗れない／食い違うなら 409 で断る（後述の checkBasedOn）
		BasedOn string `json:"based_on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s, ok := getSession(req.Session)
	if !ok || s.Original == nil {
		sessionGone(w, req.Session)
		return
	}

	// 上書き対象があるかを先に確かめる。履歴に無い ID（既に削除された等）は
	// 黙って新規保存に倒す
	id := ""
	var prev HistoryEntry
	historyMu.RLock()
	cur := loadHistory()
	if validID(req.HistoryID) {
		for _, e := range cur.Entries {
			if e.ID == req.HistoryID {
				id, prev = e.ID, e
				break
			}
		}
	}
	full := len(cur.Entries) >= maxHistory
	historyMu.RUnlock()

	overwrite := id != ""
	if overwrite {
		// **入力を認識器の読みで黙って置き換えさせない。**
		// 画面のバグ（ラベルを展開せずに保存する等）は必ずこの形で現れるので、
		// サーバ側で止める。画面が正しく動いているかに依らせないための門番
		if err := checkBasedOn(req.BasedOn, prev.SFEN); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
	}
	if !overwrite {
		// **古い局面を押し出して消すのはやめた。** 手でラベル付けした正解が
		// 黙って失われる（実際に過去そうなった）ため、上限に達したら断る。
		// 上書きは件数が増えないので通す
		if full {
			http.Error(w,
				fmt.Sprintf("履歴が上限（%d 件）です。履歴タブで不要な局面を削除してください", maxHistory),
				http.StatusInsufficientStorage)
			return
		}
		id = newID()
	}
	os.MkdirAll(dataDir, 0755)
	f, err := os.Create(filepath.Join(dataDir, id+".png"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	png.Encode(f, s.Original)
	f.Close()

	entry := HistoryEntry{
		ID:        id,
		CreatedAt: time.Now().Format("01/02 15:04"),
		SFEN:      mergeSFEN(req.SFEN, prev.SFEN),
		Source:    SourceUI,
		// 画面から保存した＝人が解析タブで見た、ということ。
		// API 経由で入った未確認の局面はここを通ると確認済みになる
		Verified: true,
		Hash:     prev.Hash,
		// 見た目の判定は人が付けたもので、保存し直しても失わせない
		// （持ち駒・手番を引き継ぐのと同じ理由。`mergeSFEN` の項）
		Look: prev.Look,
		// 最後に保存した接続元（ユーザを作らないので、誰が入力したかの代わり）
		SavedFrom: savedFrom(r),
	}
	if overwrite && prev.Source != "" {
		entry.Source = prev.Source
	}
	if s.Result != nil && s.Result.Board != nil {
		b := s.Result.Board.Bounds
		entry.BoardBounds = &BoardBounds{b.Min.X, b.Min.Y, b.Max.X, b.Max.Y}
		entry.BoundsBy = s.BoundsBy
	}
	historyMu.Lock()
	h := loadHistory()
	replaced := false
	if overwrite {
		for i := range h.Entries {
			if h.Entries[i].ID == id {
				// 一覧での位置は動かさない（直したものが先頭に飛ぶと追いにくい）
				h.Entries[i] = entry
				replaced = true
				break
			}
		}
	}
	if !replaced {
		h.Entries = append([]HistoryEntry{entry}, h.Entries...)
	}
	saveHistoryFile(h)
	historyMu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":    "ok",
		"id":        id,
		"overwrote": replaced,
		// 画面が送った盤面部分に手番・持ち駒が足されていることがあるので、
		// 実際に保存した文字列を返す（表示と保存内容を食い違わせない）
		"sfen": entry.SFEN,
	})
}

// handleHandCheck は「盤面 + 手入力した持ち駒」を駒種ごとに突き合わせる。
//
// **これは参考情報であってエラーではない。** 正しいのは画像であって、盤面が
// 全駒そろっている必要はない。**駒落ち・詰将棋では少ないほうが正常**なので、
// 不足は警告にしない（`missing` として返し、画面では注記に留める）。
// 多すぎる場合だけが認識か正解ラベルの誤りを示すので `excess` に入れる。
//
// 駒数の上限は `core/sfen` 由来（`suteme.PieceLimits`）。画面側に表を持たせない
// ためにサーバで計算する。
func handleHandCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Board string         `json:"board"`
		Hands map[string]int `json:"hands"` // 先後合計（駒台は先後を区別せず突き合わせる）
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	sente, gote := suteme.CountFromSFEN(req.Board)
	type diff struct {
		Piece string `json:"piece"`
		Total int    `json:"total"`
		Limit int    `json:"limit"`
	}
	resp := map[string]interface{}{
		"order":   suteme.HandOrder,
		"limits":  suteme.PieceLimits,
		"derived": map[string]int{},
		"excess":  []diff{},
		"missing": []diff{},
	}
	derived := map[string]int{}
	var excess, missing []diff
	for _, k := range suteme.HandOrder {
		limit := suteme.PieceLimits[k]
		onBoard := sente[k] + gote[k]
		// 盤面から逆算した駒台の枚数（「逆算」ボタンの下書き用）
		if n := limit - onBoard; n > 0 {
			derived[k] = n
		}
		total := onBoard + req.Hands[k]
		switch {
		case total > limit:
			excess = append(excess, diff{k, total, limit})
		case total < limit:
			missing = append(missing, diff{k, total, limit})
		}
	}
	resp["derived"] = derived
	if excess != nil {
		resp["excess"] = excess
	}
	if missing != nil {
		resp["missing"] = missing
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// mergeSFEN は画面が作り直した盤面部分に、既存エントリの手番・持ち駒・手数を引き継ぐ。
//
// **解析タブには手番や持ち駒を編集する UI が無い**ので、画面から送られてくるのは
// 盤面部分だけ。以前はここで `b - 1` を作って保存していたため、API 登録で受け取った
// 正確な持ち駒が、確認して保存し直した瞬間に「持ち駒なし・先手番」に化けていた。
// `-` は「無い」という積極的な主張なので、落とすより質が悪い。
//
// **分からないものは書かない。** 引き継ぐ元が無ければ盤面部分だけを保存する
// （学習は fields[0] しか見ないので、これで困ることはない）。
func mergeSFEN(board, prev string) string {
	f := strings.Fields(board)
	if len(f) == 0 {
		return prev
	}
	rest := f[1:]
	if len(rest) == 0 {
		// 画面からの保存。既存エントリが持っていれば引き継ぐ
		if p := strings.Fields(prev); len(p) > 1 {
			rest = p[1:]
		}
	}
	if len(rest) == 0 {
		return f[0]
	}
	return f[0] + " " + strings.Join(rest, " ")
}

// checkBasedOn は「入力済みの盤面を持つ局面の上書き」を、画面がその入力を
// 読み込んでいた場合だけ通す。based は画面が名乗る読み込み時の盤面、
// prev は履歴に入っている SFEN。
//
// **盤面の中身が正しいかは見ない。** 見るのは「画面が既存の入力を見ていたか」だけ。
// 二歩や玉の枚数で断ると、そういう盤を記録したい場面（認識の誤りをそのまま
// 残す・詰将棋・駒落ち）で保存できなくなる。認識器にとって盤面の合法性は
// 保存の条件にしてよい性質のものではない。
func checkBasedOn(based, prev string) error {
	pf := strings.Fields(prev)
	if len(pf) == 0 || pf[0] == "" {
		return nil // 元々盤面が無い（失う入力が無い）
	}
	bf := strings.Fields(based)
	if len(bf) == 0 {
		return fmt.Errorf("この局面には入力済みの盤面があります。" +
			"画面が読み込んだ盤面を名乗らない保存は受け付けません（based_on が空）")
	}
	if bf[0] != pf[0] {
		return fmt.Errorf("画面が読み込んだ盤面と履歴の盤面が違います。" +
			"別の場所で保存された可能性があるので、履歴から読み直してください")
	}
	return nil
}

// handleSetBoard: 手動指定の矩形で盤面を再設定する
func handleSetBoard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Session string `json:"session"`
		X1      int    `json:"x1"`
		Y1      int    `json:"y1"`
		X2      int    `json:"x2"`
		Y2      int    `json:"y2"`
		// By は座標の出どころ。人が引いたなら "manual"、履歴から戻したなら
		// **そのエントリに記録されていた値**をそのまま渡す（戻しただけで
		// 「人が引いた」に格上げしない）
		By string `json:"by"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// 潰れた矩形は 9 マスに割れない。黙って受けると盤面が (0,0)-(0,0) になり、
	// マス画像が全部 404 ＝ 画面から解析結果が消えたようにしか見えない
	// （ドラッグの向きで座標が入れ替わることがあるので絶対値で見る）
	if abs(req.X2-req.X1) < 18 || abs(req.Y2-req.Y1) < 18 {
		http.Error(w, "盤面の範囲が小さすぎます", http.StatusBadRequest)
		return
	}

	mu.Lock()
	s, ok := sessions[req.Session]
	if ok {
		s.lastUsed = sessionNow() // 触った（getSession と同じ。ここは書き換えるので mu を持ったまま）
		// **人が引いた枠も格子線へ寄せる（`SnapToGrid`）。**
		// 学習も検出も同じ一点で切り出す、というのがこの画面の前提なので、
		// ここだけ手加減した枠を通すと**同じ盤なのに引き方で結果が変わる**
		// （それを無くすための工程。_docs/detect.md「切り出しを撮り方に依らせない」）。
		// **寄せた結果はレスポンスの `bounds` で画面に返る**ので、
		// 人は実際に使われた座標を見て、必要ならもう一度引き直せる。
		// 格子が読めなければ引いた枠がそのまま残る。
		br := detect.SnapToGrid(s.Original,
			region.BoardRegionFromRect(req.X1, req.Y1, req.X2, req.Y2))
		s.Result.Board = br
		s.BoundsBy = normalizeBoundsBy(req.By)
		s.BoardImg = s.Result.drawBoard(s.Original)
	}
	mu.Unlock()

	if !ok {
		sessionGone(w, req.Session)
		return
	}

	// 色分けと駒種候補は同じ判断から出す（predictCells のコメント参照）
	mu.RLock()
	catGrid, sug := predictCells(s)
	mu.RUnlock()

	// 実際に使われた矩形を返す（正規化されるので、入れ替わった座標や
	// ドラッグの向きに関わらず画面の座標欄と一致する）
	mu.RLock()
	bb := s.Result.Board.Bounds
	mu.RUnlock()
	resp := map[string]interface{}{
		"status": "ok",
		"bounds": map[string]int{
			"x1": bb.Min.X, "y1": bb.Min.Y,
			"x2": bb.Max.X, "y2": bb.Max.Y,
		},
		"bounds_by": normalizeBoundsBy(req.By),
	}
	if catGrid != nil {
		resp["categories"] = catGrid
	}
	if sug != nil {
		resp["suggestions"] = sug
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// handleTrainHistory: 選択した保存済み局面から学習する。
// 履歴には画像・盤面座標・正解SFENが揃っているので、解析タブに読み込む操作を
// 挟まずにサーバ側だけで学習データを組み立てられる。
func handleTrainHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	defer func() {
		if rec := recover(); rec != nil {
			logger().Error("handleTrainHistory panic", "panic", rec)
			http.Error(w, fmt.Sprintf("training failed: %v", rec), http.StatusInternalServerError)
		}
	}()

	var req struct {
		IDs []string `json:"ids"`
		// NN: gobrain NN も学習し直すか。**既定は false。**
		// 主認識器の k-NN は生データから即再構築されるので、通常は要らない。
		// 詳細は trainAndSave のコメント
		NN bool `json:"nn"`
		// Job は画面が付ける印。学習の間 `/api/trainprogress?job=…` で進み具合を読む
		Job string `json:"job"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(req.IDs) == 0 {
		http.Error(w, "局面が選択されていません", http.StatusBadRequest)
		return
	}

	historyMu.RLock()
	h := loadHistory()
	historyMu.RUnlock()
	byID := make(map[string]HistoryEntry, len(h.Entries))
	for _, e := range h.Entries {
		byID[e.ID] = e
	}

	job, endJob := startTrainJob(req.Job)
	defer endJob()

	results, fresh := samplesFromEntries(req.IDs, byID, job)

	logger().Info("Training from history entries",
		"entries", len(req.IDs), "pieces", len(fresh)-countEmpty(fresh), "empty", countEmpty(fresh))
	res, err := trainAndSave(fresh, req.NN, job)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	res["entries"] = results

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(res)
}

// handleExport: 配布用の認識器を dist/ に書き出す（training/compact.go）。
//
// **ローカル限定**（`withAccessControl` がループバック以外を落とす）。
// 学習データはファイルを書く操作なので、外から叩ける口には載せない。
func handleExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		PerClass int `json:"per_class"`
	}
	// 本文が無くても既定で書き出せるようにする（デコード失敗は無視）
	json.NewDecoder(r.Body).Decode(&req)
	if req.PerClass <= 0 {
		req.PerClass = CompactPerClass
	}

	// 学習と同時に走らせない（学習データと帯が作り直されている途中の組み合わせを書き出さない。
	// 書き出しどうしも、前回の分を消してから書くので重ねない）
	trainMu.Lock()
	files, err := ExportCompact(req.PerClass)
	trainMu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var total int64
	for _, f := range files {
		total += f.Bytes
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":    "ok",
		"dir":       distDir,
		"per_class": req.PerClass,
		"bytes":     total,
		"files":     files,
	})
}

// countEmpty は空マスのサンプル数を数える
func countEmpty(samples []recognize.TrainingSample) int {
	n := 0
	for _, s := range samples {
		if s.Label == recognize.ClassEmpty {
			n++
		}
	}
	return n
}

// 学習時に盤面座標をずらして増やすクロップ（`shiftOffsets`）。
//
// **手でラベル付けした座標「ちょうど」でしか学習しないと k-NN がその
// クロップを丸暗記する。** 検出した座標は手動座標に対して数px ずれるうえ、
// 初めて見る盤では駒がマスの中で描かれる位置も違う。ずらしたクロップも
// 学習に入れることで、その食い違いを吸収する。
//
// **幅はマスの大きさに対する割合で決める（v11）。** v10 までは 1 マス 40〜115px のどの盤でも
// ±2px だった。実測（見た目LOO 252 局面 / 24 束の駒 8659 マス。誤りの数）:
//
//	                斜め4  十字4  8方向
//	マスの 5%        172    167    143
//	マスの 8%        185    167    148
//	マスの 11%       222    190    178
//	マスの 14%       269    234    233
//
// 5〜8% は横ばいなので中ほどを採る。
//
// **空マスはずらさない（v11。`samplesFromRegion` の withEmpty）。** 空の判定はずらした空サンプルが
// 無くてもほとんど変わらず（全件で 空→駒 4 → 8 マス）、配布用に間引くと、ずらした写しが枠を
// 食わないぶんむしろ良い（4000/class で 21 → 10 マス）。学習データは半分ほどになる。
const shiftFrac = 0.065

// shiftDirs はずらす向き（原点 + 8 方向）。
var shiftDirs = [][2]int{{0, 0}, {-1, -1}, {1, -1}, {-1, 1}, {1, 1}, {-1, 0}, {1, 0}, {0, -1}, {0, 1}}

// shiftOffsets は盤の外枠 r をずらす量（px）を返す。先頭は {0, 0}。
func shiftOffsets(r image.Rectangle) [][2]int {
	dx := max(1, int(math.Round(float64(r.Dx())/9*shiftFrac)))
	dy := max(1, int(math.Round(float64(r.Dy())/9*shiftFrac)))
	out := make([][2]int, len(shiftDirs))
	for i, d := range shiftDirs {
		out[i] = [2]int{d[0] * dx, d[1] * dy}
	}
	return out
}

// entryResult は学習した局面ごとの結果（どれが何枚取れたか・失敗したか）
type entryResult struct {
	ID     string `json:"id"`
	Pieces int    `json:"pieces"`
	Empty  int    `json:"empty"`
	Error  string `json:"error,omitempty"`
}

// samplesFromEntries は選んだ局面から学習サンプルを作る。
//
// **局面ごとに並列に作る。** 1 局面ずつだと全件学習（約 250 局面）で 1 分ほど
// 待たせていた。局面どうしは互いに独立（画像を読んで切り出すだけ）。
// **結果は ids の順に並べ直してから返す**ので、学習データの中身も並びも
// 1 局面ずつ作った場合と同じ（`MergeSamples` は後勝ちなので、並びが変わると
// 同じ入力に違うラベルが付いたときの勝ち負けが変わる）。
// 終わった局面の数は job に数える（並列なので、どの局面が終わったかの順は決まらない）
func samplesFromEntries(ids []string, byID map[string]HistoryEntry, job *trainJob) ([]entryResult, []recognize.TrainingSample) {
	results := make([]entryResult, len(ids))
	per := make([][]recognize.TrainingSample, len(ids))
	job.setPhase(phaseExtract, len(ids))
	parallelIndex(len(ids), min(runtime.GOMAXPROCS(0), max(len(ids), 1)), func(i int) {
		defer job.step()
		id := ids[i]
		results[i].ID = id
		e, ok := byID[id]
		if !ok {
			results[i].Error = "履歴にありません"
			return
		}
		// **画像と SFEN の対応は機械には検証できない。** API 経由で入った
		// 局面は、解析タブで人が一度見て保存し直すまで学習に使わない
		if !e.IsVerified() {
			results[i].Error = "未確認です（解析タブで内容を確認してください）"
			return
		}
		samples, err := samplesFromHistory(e)
		if err != nil {
			results[i].Error = err.Error()
			return
		}
		per[i] = samples
		empty := countEmpty(samples)
		results[i].Pieces, results[i].Empty = len(samples)-empty, empty
	})
	var fresh []recognize.TrainingSample
	for _, s := range per {
		fresh = append(fresh, s...)
	}
	return results, fresh
}

// samplesFromHistory は保存済み局面（画像 + 盤面座標 + 正解SFEN）から
// 学習サンプルを作る。空マスも ClassEmpty として含める
// （グリッド線・木目で駒に見える空マスを被覆率では分離できないため）。
// 盤面座標を `shiftOffsets` の分だけずらしたクロップも一緒に作る。
func samplesFromHistory(e HistoryEntry) ([]recognize.TrainingSample, error) {
	f, err := os.Open(filepath.Join(dataDir, e.ID+".png"))
	if err != nil {
		return nil, fmt.Errorf("画像が読めません")
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("画像のデコードに失敗しました")
	}

	// 盤面座標。`shiftOffsets` でずらした版も作る
	//
	// **保存された座標はそのままでは使わず、`SnapToGrid` で格子線へ寄せる。**
	// 推論側（`DetectBoard`）が必ず同じ工程を通るので、ここを通さないと
	// **学習と推論で切り出しが食い違う**。実測（157局面、v6 の学習データ
	// ＝スナップ前の座標で作ったもの）: 検出側にだけ `SnapToGrid` を入れると
	// 自動座標の完全一致が 133局面 → 99局面に落ちた。座標が良くなっても
	// 学習データが古い切り出しを覚えているので、揃えないと損をする。
	//
	// 人が引いた枠も同じ扱いにする。**枠の引き方（キャプチャの余白・
	// 人の手加減）を学習データに持ち込まない**のがここの狙いで、
	// 「手動指定はそのまま使う」（認識時の `WithRegion`）とは目的が違う。
	var regions []*region.BoardRegion
	if e.BoardBounds != nil {
		b := e.BoardBounds
		r := detect.SnapToGrid(img, region.BoardRegionFromRect(b.X1, b.Y1, b.X2, b.Y2)).Bounds
		for _, s := range shiftOffsets(r) {
			regions = append(regions, region.BoardRegionFromRect(
				r.Min.X+s[0], r.Min.Y+s[1], r.Max.X+s[0], r.Max.Y+s[1]))
		}
	} else {
		// 盤面座標を持たない古いエントリは自動検出に頼る。
		// 検出座標自体が信用しきれないのでずらした版は作らない
		br := detect.DetectBoard(img)
		if br == nil || detect.ValidateBoard(img, br) < 0.5 {
			return nil, fmt.Errorf("盤面座標が保存されておらず、自動検出もできません")
		}
		regions = []*region.BoardRegion{br}
	}

	fields := strings.Fields(e.SFEN)
	if len(fields) == 0 {
		return nil, fmt.Errorf("SFEN が空です")
	}

	var samples []recognize.TrainingSample
	for i, br := range regions {
		s, err := samplesFromRegion(img, br, fields[0], i == 0)
		if err != nil {
			return nil, err
		}
		samples = append(samples, s...)
	}
	if len(samples) == 0 {
		return nil, fmt.Errorf("駒が1枚も取れませんでした")
	}
	return samples, nil
}

// samplesFromRegion は1つの盤面座標から学習サンプルを作る。
// withEmpty が偽なら空マスは作らない（ずらした座標。`shiftOffsets`）
func samplesFromRegion(img image.Image, br *region.BoardRegion, board string, withEmpty bool) ([]recognize.TrainingSample, error) {
	// SFEN の解析は core/sfen に委譲する（駒文字の対応表を持たない）。
	// ParseBoard は駒のあるマスだけを呼ぶので、埋まったマスを記録しておき
	// 残りを空マスとして補う
	var samples []recognize.TrainingSample
	var occupied [9][9]bool
	err := sfen.ParseBoard(board, func(rank, file, base int, black, promoted bool) {
		if rank < 0 || rank >= 9 || file < 0 || file >= 9 {
			return
		}
		label := sfen.Letter(base)
		if label == "None" {
			return
		}
		if promoted {
			label = "+" + label
		}
		class := recognize.LabelToClass(label)
		if class < 0 || class == recognize.ClassEmpty {
			return
		}
		cell := br.ExtractCell(img, rank, file)
		if cell == nil {
			return
		}
		occupied[rank][file] = true
		// 後手は180度回転して先手向きに正規化する（推論時と揃える）
		if !black {
			cell = imaging.Rotate180(cell)
		}
		samples = append(samples, recognize.TrainingSample{
			Input: recognize.SampleInput(cell, class),
			Label: class,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("SFEN の解析に失敗しました")
	}

	if !withEmpty {
		return samples, nil
	}
	// 空マス。向きが無いので回転はしない
	for rank := 0; rank < 9; rank++ {
		for file := 0; file < 9; file++ {
			if occupied[rank][file] {
				continue
			}
			cell := br.ExtractCell(img, rank, file)
			if cell == nil {
				continue
			}
			samples = append(samples, recognize.TrainingSample{
				Input: recognize.SampleInput(cell, recognize.ClassEmpty),
				Label: recognize.ClassEmpty,
			})
		}
	}
	return samples, nil
}

// trainAndSave は既存の学習データに fresh をマージして学習データ・k-NN を更新する。
// 戻り値はそのまま JSON で返せる形。
//
// **gobrain NN の学習は trainNN が真のときだけ行う（既定は行わない）。**
// 主認識器は k-NN（`currentPredictor` が優先）で、生データから即座に組み直せる。
// 一方 NN の学習は「選んだ局面数」ではなく**累積した全サンプル数**に比例し、
// しかも 300 エポック固定なので、1 局だけ選んでも全量を学習し直す。
// 実測で 1 パターン×1 エポック = 257µs、7000 サンプルで 9 分、
// 16605 サンプル（41局面）で 21 分。局面を足すほど線形に伸びる。
// その 9 分で作られる NN は /api/recognize の比較用 SFEN（sfen_nn）にしか
// 使われないので、既定から外して明示的に回す形にしてある。
//
// **同時に呼ばれても学習データを失わない。** 学習データの読み込み → マージ → 保存と、
// それに続く k-NN・帯・向き照合の作り直しは `trainMu` で 1 本ずつ通す（`mergeTrainingData`）。
// ロックが無いと、2 人（タブ 2 つでも）が同時に「学習」を押したとき、後から保存したほうが
// 先に保存したほうのサンプルを上書きして消していた。
// NN の学習は数分〜数十分かかるので `trainMu` の外で回し、**同時に回すのは 1 本だけ**（`nnMu`）。
// 回っている間に NN を頼まれたら、学習データの更新だけをして NN は飛ばす（`nn_busy`）
func trainAndSave(fresh []recognize.TrainingSample, trainNN bool, job *trainJob) (map[string]interface{}, error) {
	data, gen, res, err := mergeTrainingData(fresh, job)
	if err != nil {
		return nil, err
	}
	res["nn"] = trainNN

	// 回さない・回せないときは、既存の NN モデルが学習データより古くなる
	skipNN := func() (map[string]interface{}, error) {
		// **既存の NN モデルは残るが、学習データより古くなる。**
		// 比較用 SFEN を「今の学習データの NN」だと誤読させないための印
		modelLock.Lock()
		nnStale = model != nil
		res["nn_stale"] = nnStale
		modelLock.Unlock()
		// 画面にファイル名を出すのはここから渡す。
		// **UI 側に名前を書かないこと**（版が上がると嘘になる。実際
		// v6 になっても「model_v3.json は古いままです」と出ていた）
		res["model_file"] = modelFile
		return res, nil
	}
	if !trainNN {
		logger().Info("Training data updated, NN training skipped", "samples", len(data.Samples))
		return skipNN()
	}
	if !nnMu.TryLock() {
		res["nn_busy"] = true
		logger().Info("Training data updated, NN training already running", "samples", len(data.Samples))
		return skipNN()
	}
	defer nnMu.Unlock()

	// クラスバランス調整してから学習
	balanced := BalanceData(data.Samples)
	res["balanced"] = len(balanced)
	res["distribution"] = ClassDistribution(balanced)
	logger().Info("Training", "raw", len(data.Samples), "balanced", len(balanced))

	job.setPhase(phaseNN, nnEpochs)
	m := TrainWithProgress(&recognize.TrainingData{Samples: balanced}, func(int) { job.step() })
	SaveModel(modelFile, m)

	modelLock.Lock()
	model = m
	// 学習している間に別の学習が学習データを更新していれば、このモデルはもう古い
	nnStale = gen != dataGen
	res["nn_stale"] = nnStale
	modelLock.Unlock()
	res["model_file"] = modelFile

	logger().Info("Training complete, model saved", "file", modelFile)

	return res, nil
}

// mergeTrainingData は既存の学習データに fresh をマージして保存し、k-NN・帯・向き照合を作り直す。
// **`trainMu` を持ったまま全部を通す**（trainAndSave）。戻り値は保存した学習データ・
// その世代（`dataGen`）・画面に返す結果
func mergeTrainingData(fresh []recognize.TrainingSample, job *trainJob) (*recognize.TrainingData, uint64, map[string]interface{}, error) {
	job.setPhase(phaseWait, 0) // 別の人の学習が書いている間は待つ
	trainMu.Lock()
	defer trainMu.Unlock()
	job.setPhase(phaseMerge, 0)

	// 既存の学習データを読み込む（v4 が無ければ旧版から引き継ぐ）
	var existing []recognize.TrainingSample
	if e, path := loadExistingTrainingData(); e != nil {
		existing = e.Samples
		logger().Info("Loaded existing samples", "samples", len(existing), "file", path)
	}

	// 入力長が合わないサンプルを除外
	existing, skippedOld := filterByInputSize(existing)
	fresh, skippedNew := filterByInputSize(fresh)
	if skipped := skippedOld + skippedNew; skipped > 0 {
		logger().Warn("Skipped samples with wrong input size", "samples", skipped)
	}

	// 既存分と今回分を入力の内容でマージして重複を除く。
	// これが無いと「学習」を押すたびに同じサンプルが二重に積まれる
	// （毎回「既存ファイルの全件 + 今回分」を保存し直すため）。
	beforeMerge := len(existing) + len(fresh)
	var data recognize.TrainingData
	data.Samples = MergeSamples(existing, fresh)
	duplicates := beforeMerge - len(data.Samples)
	if duplicates > 0 {
		logger().Info("Merged samples", "before", beforeMerge, "after", len(data.Samples), "duplicates", duplicates)
	}

	if len(data.Samples) == 0 {
		return nil, 0, nil, fmt.Errorf("学習データがありません")
	}

	// 学習データを保存（生データ全件）。**これに失敗したら先へ進まない。**
	// ラベル付けした正解が消えたのに「学習完了」と出るのが一番まずい
	if err := recognize.SaveTrainingData(dataFile, &data); err != nil {
		return nil, 0, nil, fmt.Errorf("学習データを保存できませんでした: %w", err)
	}

	// k-NN は生データから即再構築（学習不要）
	kn := recognize.NewKNN(data.Samples)
	modelLock.Lock()
	if kn != nil {
		knn = kn
	}
	dataGen++
	gen := dataGen
	modelLock.Unlock()

	// 盤の縁の帯（1マス滑りの判定器）も作り直す。
	// **選んだ局面ではなく確認済みの全局面から毎回ゼロで作る**
	// （1 局面あたり 8 本しか無いので数秒。累積すると消した局面の帯が残る）。
	job.setPhase(phaseStrip, 0)
	stripCount, err := rebuildStripData()
	if err != nil {
		// **ここで失敗しても学習は成功扱いにする。** 帯データは history から
		// いつでも作り直せるうえ、無ければ滑りの補正をしないだけで検出は動く
		logger().Warn("Strip data rebuild failed", "err", err)
	}
	if stripCount > 0 {
		logger().Info("Rebuilt strip data", "strips", stripCount)
	}

	// 向きの回転照合だけを担う間引きデータも作り直す（配布用）。
	// **学習データの部分集合を抜くだけなので数十 ms。**
	// ここが古いと、NN を配った先だけ向きが古い盤で照合されることになる
	job.setPhase(phaseOrient, 0)
	orientCount, err := rebuildOrientData(data.Samples)
	if err != nil {
		// 帯と同じく、失敗しても学習は成功扱い（いつでも作り直せる）
		logger().Warn("Orient data rebuild failed", "err", err)
	}

	res := map[string]interface{}{
		"status":     "ok",
		"samples":    len(data.Samples),
		"strips":     stripCount,
		"orient":     orientCount,
		"duplicates": duplicates,
		// 分布は生データから出す。NN を回さない場合も学習データの中身は見たい
		"distribution": ClassDistribution(data.Samples),
	}
	return &data, gen, res, nil
}

// filterByInputSize は入力長が合わないサンプルを取り除き、除いた件数を返す
func filterByInputSize(samples []recognize.TrainingSample) ([]recognize.TrainingSample, int) {
	valid := samples[:0]
	for _, s := range samples {
		if len(s.Input) == recognize.InputSize {
			valid = append(valid, s)
		}
	}
	return valid, len(samples) - len(valid)
}

// handleRecognize: 学習済みモデルで盤面を認識する
func handleRecognize(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Session string `json:"session"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	m := currentPredictor()
	if m == nil {
		http.Error(w, "Model not trained yet", http.StatusBadRequest)
		return
	}

	s, ok := getSession(req.Session)
	if !ok {
		sessionGone(w, req.Session)
		return
	}
	if s.Result.Board == nil {
		http.NotFound(w, r)
		return
	}

	// **マスごとの結果（以前の `cells`）は返さない。** 画面は SFEN と駒数検証しか
	// 読んでおらず、そのためだけに 81マスを 1 マスずつ推論し直していた
	// （学習データ全件で 1 回 1.8 秒。`RecognizeBoard` は並列で 0.15 秒）。
	// マスごとの候補が要るなら `/api/analyze` / `/api/setboard` の suggestions を使う
	sfen := recognize.RecognizeBoard(s.Original, s.Result.Board, m)
	validation := suteme.ValidatePieces(sfen)

	resp := map[string]interface{}{
		"sfen":       sfen,
		"validation": validation,
	}
	// k-NN 使用時、gobrain モデルもあれば比較用に NN の結果も返す
	modelLock.RLock()
	usingKNN := knn != nil
	nnModel := model
	stale := nnStale
	modelLock.RUnlock()
	if usingKNN {
		resp["engine"] = "knn"
		if nnModel != nil {
			resp["sfen_nn"] = recognize.RecognizeBoard(s.Original, s.Result.Board, nnModel)
			// 学習データを更新したあと NN を回していないなら、この結果は古い
			resp["nn_stale"] = stale
		}
	} else {
		resp["engine"] = "nn"
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}
