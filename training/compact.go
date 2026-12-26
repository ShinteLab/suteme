package training

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/ShinteLab/suteme/internal/recognize"
)

// 配布用の認識器を書き出す。
//
// **学習データは全件を配らず、クラスごとに間引く。** 全件は 52MB で、読む時間も件数に比例する。
// しかも**学習データを配ることは、盤の画像を配るのとほぼ同じ**（_docs/distribution.md「認識器を配る」）。
//
// **向き照合データ（`orient_data_v4.bin`）は要らない。** 書き出すのは
// 学習データと同じ形式で、読む側は k-NN として構築する＝自分で照合できる。

// CompactPerClass は配布用に残すクラスごとのサンプル数の既定値。**空マスも残す**
// （k-NN は `ClassEmpty` との一致で空を確定するので、抜くと空判定が分類器頼みになる）。
//
// 実測（v11。誤りは見た目LOO 252 局面 / 24 束・検出した座標の 20412 マス中。大きさは -gzip、
// 時間は 40 局面を矩形で渡した 1 枚の中央値）:
//
//	             誤り   空→駒   .gz      1 枚
//	v10 1000     345     45     20.9MB   22ms
//	4000         166     10     14.8MB   42ms
//	全件         141      8       —      89ms
//
// 手動座標では 1000 → 2000 → 3000 → 4000 → 6000 と増やすほど誤りが減り、4000 から先は
// 1000 件足しても 10 マス前後しか減らない。
const CompactPerClass = 4000

// distDir は書き出し先。**カレントに直接書かない。**
// 名前は受け取る側でそのまま使える正式名（`training_data_v11.bin`）にするので、
// 同じディレクトリに置くと**手元の学習データ全件を上書きしてしまう**。
const distDir = "dist"

// BuildCompactData は配布用に学習データを間引く（空マスも残す）。
func BuildCompactData(samples []recognize.TrainingSample, perClass int) []recognize.TrainingSample {
	return thinByClass(samples, perClass, true)
}

// ExportedFile は書き出したファイル 1 つ
type ExportedFile struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Bytes   int64  `json:"bytes"`
	Samples int    `json:"samples,omitempty"`
	Note    string `json:"note"`
}

// ExportCompact は配布用の認識器を `dist/` に書き出す（画面の「配布用に書き出す」・`POST /api/export`）。
func ExportCompact(perClass int) ([]ExportedFile, error) {
	return ExportCompactTo(ExportOptions{PerClass: perClass})
}

// ExportOptions は配布用の書き出しの行き先と形（2026-10-04）。
type ExportOptions struct {
	// Dir は書き出し先。空なら `dist/`。**データディレクトリそのものは断る**
	// （正式名で書くので、手元の学習データ全件を上書きしてしまう）。
	Dir string
	// PerClass は 1クラスあたりに残す件数。
	PerClass int
	// Gzip は `.gz` を付けて圧縮して書く。**焼き込む側（ikkyoku）向け**で、
	// exe に入れる大きさが半分以下になる（実測 24.8MB → 10.6MB）。
	// ⚠️ **`LoadPredictor` は .gz を読まない**（そのまま置いて使う形ではなくなる）。
	Gzip bool
}

// ExportInfoFile は書き出しの記録（ExportInfo）の名前。書き出し先に一緒に置く。
const ExportInfoFile = "export.json"

// ExportInfo は書き出しの記録。**受け取る側がいつのどの書き出しかを知るため**のもので、
// 認識には使わない（ikkyoku は焼き込んだものと置いたものの新旧を Date で比べる）。
type ExportInfo struct {
	Date time.Time `json:"date"`
	// PerClass は駒種ごとの上限（`ExportCompactTo`）、Keep は比率を保って残した合計（`ExportStarter`）。
	// 使わなかったほうは 0。
	PerClass int `json:"per_class"`
	Keep     int `json:"keep,omitempty"`
	// Source は中身の出所。**描いた盤だけなら `synth`**（`ExportStarter`）。手元の局面から作ったものは空。
	Source string `json:"source,omitempty"`
	// Version は入門用モデルの版（1 からの通し番号。**suteme の版とは別**。_docs/release.md）。無ければ 0。
	Version     int      `json:"version,omitempty"`
	Samples     int      `json:"samples"`
	From        string   `json:"from"`
	FromSamples int      `json:"from_samples"`
	Gzip        bool     `json:"gzip"`
	Files       []string `json:"files"`
}

// ExportCompactTo は配布用の認識器を o.Dir に書き出す。
//
// **盤の縁の帯（`strip_data_v1.bin`）も一緒に置く。** 無いと盤面検出が
// 157/157 → 152/157 になる（1マス滑りが直らない）ので、
// 学習データだけ渡すと**受け取った側だけ検出が別物**になる。
// 中身は変えずにそのまま複製する（間引く意味が無いほど小さい）。
//
// ⚠️ **書き出し先にある前回の同じ名前のもの（圧縮した版・しない版の両方）は消してから書く。**
// 片方だけ残ると、受け取る側が古いほうを読む。**知らない名前のファイルには触らない**
// （書き出し先は任意のディレクトリなので）。
func ExportCompactTo(o ExportOptions) ([]ExportedFile, error) {
	if o.PerClass <= 0 {
		return nil, fmt.Errorf("1クラスあたりの件数は 1 以上にしてください")
	}
	dir, err := exportDir(o.Dir)
	if err != nil {
		return nil, err
	}
	data, path := loadExistingTrainingData()
	if data == nil || len(data.Samples) == 0 {
		return nil, fmt.Errorf("学習データがありません")
	}
	return writePack(dir, pack{
		samples: BuildCompactData(data.Samples, o.PerClass),
		note: fmt.Sprintf("駒種の認識（k-NN）。%s の %d 件から 1クラス %d 件まで間引いたもの",
			path, len(data.Samples), o.PerClass),
		// 帯はそのまま複製
		strip: func(dst string) (int64, error) { return copyFileAs(stripFile, dst, o.Gzip) },
		info: ExportInfo{
			PerClass: o.PerClass, From: path, FromSamples: len(data.Samples), Gzip: o.Gzip,
		},
	})
}

// exportDir は書き出し先を決める（空なら `dist/`）。データディレクトリそのものは断る。
func exportDir(dir string) (string, error) {
	if dir == "" {
		dir = distDir
	}
	if same, err := sameDir(dir, "."); err == nil && same {
		return "", fmt.Errorf("書き出し先がデータディレクトリと同じです（手元の学習データを上書きしてしまいます）: %s", dir)
	}
	return dir, nil
}

// pack は書き出す配布セットの中身。
type pack struct {
	samples []recognize.TrainingSample
	note    string
	// strip は帯の教師データを dst に書き、大きさを返す。
	// 無ければ os.IsNotExist のエラーを返す（判定器が無くても検出は動くので、帯なしで書き出す）
	strip func(dst string) (int64, error)
	// info の Date・Samples・Files は writePack が埋める
	info ExportInfo
}

// writePack は配布セット（学習データ・帯・記録）を dir に書く。
func writePack(dir string, p pack) ([]ExportedFile, error) {
	if len(p.samples) == 0 {
		return nil, fmt.Errorf("間引いた結果が空になりました")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	for _, name := range []string{recognize.DefaultDataFile, stripFile, ExportInfoFile} {
		os.Remove(filepath.Join(dir, name))
		os.Remove(filepath.Join(dir, name+".gz"))
	}

	// **受け取る側がそのまま使える名前で書く**（`LoadPredictor` は
	// ファイル名を決め打ちで探す）。`dist/` に置くのは手元の全件を守るため
	name, stripName := recognize.DefaultDataFile, stripFile
	if p.info.Gzip {
		name += ".gz"
		stripName += ".gz"
	}
	dst := filepath.Join(dir, name)
	if err := saveTrainingDataAs(dst, &recognize.TrainingData{Samples: p.samples}, p.info.Gzip); err != nil {
		return nil, err
	}
	out := []ExportedFile{{
		Name: name, Path: dst, Bytes: fileSize(dst), Samples: len(p.samples), Note: p.note,
	}}

	stripDst := filepath.Join(dir, stripName)
	if n, err := p.strip(stripDst); err == nil {
		out = append(out, ExportedFile{
			Name: stripName, Path: stripDst, Bytes: n,
			Note: "盤面検出の1マス滑りの補正。無いと 157/157 → 152/157 になる",
		})
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	// 書き出しの記録は**最後に**書く（揃っていない途中の状態を「書き出し済み」と読ませない）。
	info := p.info
	info.Date, info.Samples = time.Now(), len(p.samples)
	for _, f := range out {
		info.Files = append(info.Files, f.Name)
	}
	b, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return nil, err
	}
	infoPath := filepath.Join(dir, ExportInfoFile)
	if err := os.WriteFile(infoPath, b, 0o644); err != nil {
		return nil, err
	}
	out = append(out, ExportedFile{Name: ExportInfoFile, Path: infoPath, Bytes: int64(len(b)),
		Note: "書き出しの記録（日時・件数）。受け取る側が新旧を比べるのに使う"})

	logger().Info("Exported distribution set", "dir", dir, "samples", len(p.samples),
		"perClass", info.PerClass, "keep", info.Keep, "source", info.Source, "gzip", info.Gzip)
	return out, nil
}

// sameDir は a と b が同じディレクトリを指すか（無いディレクトリは違うとみなす）。
func sameDir(a, b string) (bool, error) {
	sa, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	sb, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	return os.SameFile(sa, sb), nil
}

// saveTrainingDataAs は学習データを書く。gz なら圧縮して書く（一時ファイル + rename）。
func saveTrainingDataAs(dst string, data *recognize.TrainingData, gz bool) error {
	if !gz {
		return recognize.SaveTrainingData(dst, data)
	}
	raw := dst + ".raw"
	if err := recognize.SaveTrainingData(raw, data); err != nil {
		return err
	}
	defer os.Remove(raw)
	_, err := copyFileAs(raw, dst, true)
	return err
}

// copyFileAs は src を dst へ複製する（gz なら圧縮して）。書いた大きさを返す。
func copyFileAs(src, dst string, gz bool) (int64, error) {
	if !gz {
		return copyFile(src, dst)
	}
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".tmp*")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	zw, err := gzip.NewWriterLevel(tmp, gzip.BestCompression)
	if err != nil {
		tmp.Close()
		return 0, err
	}
	if _, err := io.Copy(zw, in); err != nil {
		tmp.Close()
		return 0, err
	}
	if err := zw.Close(); err != nil {
		tmp.Close()
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		return 0, err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return 0, err
	}
	return fileSize(dst), nil
}

func fileSize(p string) int64 {
	fi, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return fi.Size()
}

// copyFile は src を dst へそのまま複製し、書いた大きさを返す。
// **一時ファイル + rename** にしてあるのは、途中で落ちたときに
// 中途半端なファイルを配ってしまわないため（学習データの保存と同じ理由）。
func copyFile(src, dst string) (int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".tmp*")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	n, err := io.Copy(tmp, in)
	if err != nil {
		tmp.Close()
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		return 0, err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return 0, err
	}
	return n, nil
}
