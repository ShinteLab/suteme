// suteme-synth は OFL フォントだけから将棋盤の学習画像を合成し、
// 学習サーバの data ディレクトリと同じ形で書き出すコマンド。
// 中継や他者の画像を一切含まないスターターモデルを作るためのもの。
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// 出力する history.json の形（training/server.go の HistoryData と同じ JSON タグ）。
type boardBounds struct {
	X1 int `json:"x1"`
	Y1 int `json:"y1"`
	X2 int `json:"x2"`
	Y2 int `json:"y2"`
}

type historyEntry struct {
	ID          string       `json:"id"`
	CreatedAt   string       `json:"created_at"`
	SFEN        string       `json:"sfen"`
	BoardBounds *boardBounds `json:"board_bounds"`
	Source      string       `json:"source"`
	Verified    bool         `json:"verified"`
}

type historyData struct {
	Entries []historyEntry `json:"entries"`
}

const (
	sourceSynth = "synth"
	// 同じ seed で同じ出力になるよう、作成日時は固定値にする
	createdAt = "01/01 00:00"
)

type config struct {
	fontsDir string
	outDir   string
	n        int
	text     int // 文字だけの盤の数（n とは別に足す）
	seed     uint64
	style    string
	workers  int // 0 なら GOMAXPROCS
}

func main() {
	var c config
	flag.StringVar(&c.fontsDir, "fonts", "", "OFL フォント(.ttf)のディレクトリ")
	flag.StringVar(&c.outDir, "out", "", "出力先（<out>/data に書き出す）")
	flag.IntVar(&c.n, "n", 400, "生成する盤の数")
	flag.IntVar(&c.text, "text", 0, "駒の形を描かない、文字だけの盤を足す数（-n の盤の絵は変わらない）")
	flag.Uint64Var(&c.seed, "seed", 1, "乱数の種")
	flag.StringVar(&c.style, "style", "mix", "real | cg | mix")
	flag.Parse()

	start := time.Now()
	if err := run(c); err != nil {
		fmt.Fprintln(os.Stderr, "suteme-synth:", err)
		os.Exit(1)
	}
	fmt.Printf("%d 枚を %s に生成しました（%.1f 秒）\n", c.n+c.text, filepath.Join(c.outDir, "data"), time.Since(start).Seconds())
}

// boardRand は seed と通し番号だけから決まる乱数を返す（並列度に依存しない）。
func boardRand(seed uint64, index int) *rand.Rand {
	return rand.New(rand.NewPCG(seed, uint64(index)*0x9e3779b97f4a7c15+0x5851f42d4c957f2d))
}

// labelSeed は段・筋の数字の乱数を、盤の乱数と分けるための値。
// 分けてあるので、数字の描き方を変えても盤と駒の絵は変わらない（精度を比べやすい）。
const labelSeed = 0xc2b2ae3d27d4eb4f

// generate は 1 枚分の画像と履歴エントリを作る。
func generate(lib *fontLib, seed uint64, index int, style string) (*image.RGBA, historyEntry, position) {
	r := boardRand(seed, index)
	real := style == "real" || (style == "mix" && r.Float64() < 0.65)
	pos := randomPosition(r)
	img, bounds := render(r, boardRand(seed^labelSeed, index), lib, pos, real, false)
	return img, historyEntry{
		ID:          fmt.Sprintf("synth-%05d", index+1),
		CreatedAt:   createdAt,
		SFEN:        pos.sfen(),
		BoardBounds: &bounds,
		Source:      sourceSynth,
		Verified:    true,
	}, pos
}

// generateText は文字だけの盤（text.go）を 1 枚作る。
func generateText(lib *fontLib, seed uint64, index int) (*image.RGBA, historyEntry) {
	r := boardRand(seed^textSeed, index)
	pos := randomPosition(r)
	img, bounds := render(r, boardRand(seed^textSeed^labelSeed, index), lib, pos, false, true)
	return img, historyEntry{
		ID:          fmt.Sprintf("synth-text-%05d", index+1),
		CreatedAt:   createdAt,
		SFEN:        pos.sfen(),
		BoardBounds: &bounds,
		Source:      sourceSynth,
		Verified:    true,
	}
}

// checkExisting は、合成以外のエントリを持つ history.json を上書きしないための確認。
// 戻り値は以前に生成した ID。
func checkExisting(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var h historyData
	if err := json.Unmarshal(b, &h); err != nil {
		return nil, fmt.Errorf("%s を読めないので上書きしません: %w", path, err)
	}
	var ids []string
	for _, e := range h.Entries {
		if e.Source != sourceSynth {
			return nil, fmt.Errorf("%s に合成以外のエントリ(%q)があるので書き込みません", path, e.ID)
		}
		ids = append(ids, e.ID)
	}
	return ids, nil
}

func run(c config) error {
	if c.fontsDir == "" || c.outDir == "" {
		return errors.New("-fonts と -out を指定してください")
	}
	if c.n <= 0 {
		return errors.New("-n は 1 以上にしてください")
	}
	if c.text < 0 {
		return errors.New("-text は 0 以上にしてください")
	}
	switch c.style {
	case "real", "cg", "mix":
	default:
		return fmt.Errorf("-style は real / cg / mix のいずれか: %q", c.style)
	}
	dataDir := filepath.Join(c.outDir, "data")
	histPath := filepath.Join(dataDir, "history.json")
	oldIDs, err := checkExisting(histPath)
	if err != nil {
		return err
	}
	lib, err := loadFonts(c.fontsDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}

	workers := c.workers
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	total := c.n + c.text
	entries := make([]historyEntry, total)
	errs := make([]error, total)
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(workers, total) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				var img *image.RGBA
				var e historyEntry
				if i < c.n {
					img, e, _ = generate(lib, c.seed, i, c.style)
				} else {
					img, e = generateText(lib, c.seed, i-c.n)
				}
				entries[i] = e
				errs[i] = writePNG(filepath.Join(dataDir, e.ID+".png"), img)
			}
		}()
	}
	for i := range total {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}

	// 前回より枚数を減らしたときの取り残しを消す（自分が作った ID だけ）
	current := map[string]bool{}
	for _, e := range entries {
		current[e.ID] = true
	}
	for _, id := range oldIDs {
		if !current[id] && strings.HasPrefix(id, "synth-") && filepath.Base(id) == id {
			os.Remove(filepath.Join(dataDir, id+".png"))
		}
	}

	b, err := json.MarshalIndent(historyData{Entries: entries}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(histPath, b, 0o644)
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
