// suteme-training はラベリング・学習用Webサーバの起動コマンド。
// サーバ本体の実装は suteme/training パッケージにある。
//
//	suteme-training [-addr localhost[:8080]] [-port 8080] [-base /st] [-trusted-proxy 192.168.1.10] [-log logs] [-log-level info] [データディレクトリ]
//	suteme-training -export [-out dist] [-gzip] [-per-class 4000] [データディレクトリ]
//	suteme-training -export-starter [-out dist] [-gzip] [-keep 36000] [-model-version 1] <描いた盤のディレクトリ>
//	suteme-training -check-starter <書き出した入門用モデルのディレクトリ>
//
// -addr は待ち受けるアドレス（既定は空＝全インターフェース）。リバースプロキシの裏に置くなら
// -addr localhost:8080 でループバックだけにする。ホストだけなら -port のポートを使う。
// -addr にポートを書いたうえで -port も指定したらエラーにする（どちらを使うか黙って決めない）。
// プロキシ経由の相手は、プロキシのヘッダ（X-Forwarded-For / Forwarded / X-Real-IP）が指す
// 接続元で判定する。同じマシンからならローカル、他のマシンからは外部（登録だけ）になる。
// ⚠️ ヘッダを付けないプロキシだと全員が「ローカル」になる（training.ServeWith）。
// ヘッダを信じるのは直接の相手が localhost のときだけ。別のマシンのプロキシを挟むなら
// -trusted-proxy 192.168.1.10,10.0.0.0/8 のように並べる（接続元を割り出すのに使うだけで、
// そのプロキシを通った相手はローカルにならない。localhost は常に信頼するので書かない）。
//
// -base はサーバを載せるパス。-base /st なら http://localhost:8080/st/ で動く
// （プロキシは /st を付けたまま転送する。剥がして転送するなら -base は要らない）。
//
// データディレクトリ（data/・training_data_v11.bin など）を省略すると
// カレントディレクトリを使う。training パッケージのパスはすべて
// カレントディレクトリからの相対なので、起動時にそこへ移る。
//
// -export はサーバを起動せず、**配布用の書き出し**（履歴タブ「配布用に書き出す」・
// `POST /api/export` と同じ `training.ExportCompact`）だけをして終わる。
// 認識器を焼き込んで配る側（ikkyoku の `task model:copy`）が、画面を開かずに
// `dist/` を作るための口（2026-10-04）。-out で書き出し先を選べる（ikkyoku なら
// `_cmd/ikkyoku/model` を指し、-gzip で exe に入れる大きさを抑える）。
//
// -export-starter は**描いた盤だけの入門用モデル**（公開用。_docs/starter-model.md）を書き出して終わる。
// ディレクトリには `_cmd/suteme-synth` の出力先を渡す。描いた盤でない局面が混じっていたら断る。
// 件数は -keep（合計。駒種の比率を保つ）。-out と -gzip は -export と同じ。
// -model-version は記録に残すモデルの版（suteme の版とは別の通し番号。公開するものは _cmd/build.go starter が付ける）。
//
// -check-starter は、書き出した入門用モデルがそのまま配ってよいものか確かめて終わる（何も書かない。training.CheckStarter）。
//
// ログは標準エラーと、日ごとのファイル（既定は <データディレクトリ>/logs/suteme-training-YYYY-MM-DD.log）に出す。
// -log で置き場所を変えられ（起動した場所からの相対）、-log - ならファイルには書かない。
// -log-level は debug / info / warn / error（既定 info）。異常終了の出力は同じ場所の crash.log（logfile.go）。
package main

import (
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ShinteLab/suteme/training"
)

func main() {
	port := flag.String("port", "8080", "待ち受けるポート")
	base := flag.String("base", "", "サーバを載せるパス（/st なら http://host:port/st/ で動く。既定はルート）")
	addr := flag.String("addr", "", "待ち受けるアドレス（host か host:port。既定は全インターフェース。リバースプロキシの裏なら localhost:8080）")
	trusted := flag.String("trusted-proxy", "", "信頼する別のマシンのプロキシ（IP か CIDR をカンマ区切り。localhost は常に信頼するので書かない）")
	export := flag.Bool("export", false, "サーバを起動せず、配布用の認識器を dist/ に書き出して終わる")
	perClass := flag.Int("per-class", training.CompactPerClass, "-export で 1クラスあたりに残す件数")
	starter := flag.Bool("export-starter", false, "サーバを起動せず、描いた盤だけの入門用モデルを書き出して終わる（ディレクトリは suteme-synth の出力先）")
	keep := flag.Int("keep", training.StarterKeep, "-export-starter で残す件数の合計（駒種の比率は保つ）")
	modelVersion := flag.Int("model-version", 0, "-export-starter で記録に残すモデルの版（0 なら書かない）")
	checkStarter := flag.Bool("check-starter", false, "サーバを起動せず、書き出した入門用モデルが配ってよいものか確かめて終わる")
	out := flag.String("out", "", "-export / -export-starter の書き出し先（既定はデータディレクトリの下の dist）")
	gz := flag.Bool("gzip", false, "-export / -export-starter で圧縮して書く（.gz。焼き込む側向け）")
	logDir := flag.String("log", "", "ログファイルの置き場所（既定はデータディレクトリの下の logs。- ならファイルに書かない）")
	logLevel := flag.String("log-level", "info", "ログのレベル（debug / info / warn / error）")
	flag.Usage = func() {
		name := filepath.Base(os.Args[0])
		fmt.Fprintf(flag.CommandLine.Output(), "使い方: %s [-addr localhost[:8080]] [-port 8080] [-base /st] [-trusted-proxy 192.168.1.10] [データディレクトリ]\n", name)
		fmt.Fprintf(flag.CommandLine.Output(), "        %s -export [-out dist] [-gzip] [-per-class %d] [データディレクトリ]\n", name, training.CompactPerClass)
		fmt.Fprintf(flag.CommandLine.Output(), "        %s -export-starter [-out dist] [-gzip] [-keep %d] [-model-version 1] <描いた盤のディレクトリ>\n", name, training.StarterKeep)
		fmt.Fprintf(flag.CommandLine.Output(), "        %s -check-starter <書き出した入門用モデルのディレクトリ>\n", name)
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 1 {
		flag.Usage()
		os.Exit(2)
	}
	if *export && *starter {
		log.Fatal("-export と -export-starter は一緒に指定できません")
	}
	if *checkStarter {
		if *export || *starter || flag.NArg() != 1 {
			log.Fatal("-check-starter には、書き出した入門用モデルのディレクトリだけを指定します")
		}
		info, err := training.CheckStarter(flag.Arg(0))
		if err != nil {
			log.Fatal(err)
		}
		name := "版なし"
		if info.Version > 0 {
			name = fmt.Sprintf("版 %d", info.Version)
		}
		fmt.Printf("描いた盤だけの入門用モデル（%s）: %d サンプル\n", name, info.Samples)
		return
	}
	portSet := false
	flag.Visit(func(f *flag.Flag) { portSet = portSet || f.Name == "port" })
	listen, err := listenAddr(*addr, *port, portSet)
	if err != nil {
		log.Fatal(err)
	}
	// -base と -trusted-proxy も先に確かめる（学習データを読み込んでから止めない）
	if _, err := training.NormalizeBase(*base); err != nil {
		log.Fatal(err)
	}
	proxies := strings.Split(*trusted, ",")
	if _, err := training.ParseTrustedProxies(proxies); err != nil {
		log.Fatal(err)
	}
	level, err := parseLogLevel(*logLevel)
	if err != nil {
		log.Fatal(err)
	}
	// -out と -log は**起動した場所からの相対**で受ける（下でデータディレクトリへ移るので、先に絶対パスにする）。
	for _, p := range []*string{out, logDir} {
		if *p == "" || *p == "-" {
			continue
		}
		abs, err := filepath.Abs(*p)
		if err != nil {
			log.Fatal(err)
		}
		*p = abs
	}
	if dir := flag.Arg(0); dir != "" {
		if err := enterDataDir(dir); err != nil {
			log.Fatal(err)
		}
	}
	// 既定のログの置き場所はデータディレクトリの下（データと一緒に残る）
	if *logDir == "" {
		*logDir = "logs"
	}
	logAt, closeLog, err := setupLogging(*logDir, level)
	if err != nil {
		log.Fatal(err)
	}
	defer closeLog()
	wd, _ := os.Getwd()
	slog.Info("suteme-training", "data", wd, "log", logAt, "level", level.String())
	if *export {
		if err := printExported(training.ExportCompactTo(training.ExportOptions{Dir: *out, PerClass: *perClass, Gzip: *gz})); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *starter {
		if err := printExported(training.ExportStarter(training.StarterOptions{Dir: *out, Keep: *keep, Gzip: *gz, Version: *modelVersion})); err != nil {
			log.Fatal(err)
		}
		return
	}
	log.Fatal(training.ServeWith(training.ServeOptions{Addr: listen, Base: *base, TrustedProxies: proxies, LogDir: logAt}))
}

// listenAddr は -addr と -port から待ち受けるアドレス（host:port）を作る。
//
//   - -addr が空 → 全インターフェースの -port（":8080"）
//   - -addr がホストだけ（"localhost" / "::1" / "[::1]"）→ そのホストの -port
//   - -addr にポートがある（"localhost:8888" / ":8888" / "[::1]:8888"）→ そのまま。
//     **-port も明示されていればエラー**（同じ値でも。どちらを正とするか曖昧になるため）
func listenAddr(addr, port string, portSet bool) (string, error) {
	if addr == "" {
		return ":" + port, nil
	}
	if _, p, err := net.SplitHostPort(addr); err == nil && p != "" {
		if portSet {
			return "", fmt.Errorf("-addr %q と -port %s の両方でポートを指定しています（どちらか一方にします）", addr, port)
		}
		return addr, nil
	}
	host := strings.TrimSuffix(addr, ":")
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	return net.JoinHostPort(host, port), nil
}

// printExported は書き出したファイルを並べる。
// **-export の中身は画面の「配布用に書き出す」と同じ**（`training.ExportCompact`）。
// 出力先は -out（既定はデータディレクトリの下の `dist/`。手元の全件を上書きしないため。compact.go）。
func printExported(files []training.ExportedFile, err error) error {
	if err != nil {
		return fmt.Errorf("配布用に書き出せませんでした: %w", err)
	}
	for _, f := range files {
		fmt.Printf("%s  %.1f MB", f.Path, float64(f.Bytes)/(1<<20))
		if f.Samples > 0 {
			fmt.Printf("  %d サンプル", f.Samples)
		}
		fmt.Printf("\n    %s\n", f.Note)
	}
	return nil
}

// enterDataDir はデータディレクトリへ移る。**無いディレクトリは作らない。**
// 作ると空の data/ で起動して「履歴が消えた」ように見えるため
func enterDataDir(dir string) error {
	st, err := os.Stat(dir)
	if err != nil {
		// 以前は位置引数がポートだった。古い使い方を黙って別の意味に取らない
		if _, nerr := strconv.Atoi(dir); nerr == nil {
			return fmt.Errorf("データディレクトリ %q がありません（ポートは -port %s で指定します）", dir, dir)
		}
		return fmt.Errorf("データディレクトリ %q がありません: %w", dir, err)
	}
	if !st.IsDir() {
		return fmt.Errorf("%q はディレクトリではありません", dir)
	}
	return os.Chdir(dir)
}
