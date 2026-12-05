package main

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

// ログの出し先を決めるのはアプリ（このコマンド）だけ。training パッケージは
// `*slog.Logger` を受け取るだけで、出力先もレベルも持たない（親の AGENTS.md）。
//
// **ファイルにも書く。** リバースプロキシの裏で動かすとコンソールが残らないので、
// 標準エラーだけだと不具合を追えない（2026-12-06）。
//   - 日ごとのファイル `suteme-training-YYYY-MM-DD.log` に追記する（日付が変われば次のファイルへ）
//   - 標準エラーにも同じものを出す（手元で起動したときはコンソールで見られる）
//   - **古いファイルは消さない**（不具合を追うための記録。要らなければ手で消す）
//   - 異常終了（panic・fatal error）の出力は `crash.log` に追記する。slog を通らないので別に受ける

// logFilePrefix はログファイルの名前の頭
const logFilePrefix = "suteme-training-"

// dailyFile は日付が変わるたびに次のファイルへ移る io.Writer
type dailyFile struct {
	mu  sync.Mutex
	dir string
	now func() time.Time

	day string
	f   *os.File
}

func newDailyFile(dir string, now func() time.Time) (*dailyFile, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	d := &dailyFile{dir: dir, now: now}
	// 起動時に開けるかを確かめる（書けない場所を指していたら起動しない）
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.openLocked(now().Format("2006-01-02")); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *dailyFile) path(day string) string {
	return filepath.Join(d.dir, logFilePrefix+day+".log")
}

func (d *dailyFile) openLocked(day string) error {
	f, err := os.OpenFile(d.path(day), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if d.f != nil {
		d.f.Close()
	}
	d.f, d.day = f, day
	return nil
}

func (d *dailyFile) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if day := d.now().Format("2006-01-02"); day != d.day {
		if err := d.openLocked(day); err != nil {
			return 0, err
		}
	}
	return d.f.Write(p)
}

func (d *dailyFile) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.f == nil {
		return nil
	}
	err := d.f.Close()
	d.f = nil
	return err
}

// parseLogLevel は -log-level の値を slog のレベルにする
func parseLogLevel(s string) (slog.Level, error) {
	var l slog.Level
	if err := l.UnmarshalText([]byte(strings.TrimSpace(s))); err != nil {
		return 0, fmt.Errorf("-log-level %q は debug / info / warn / error のどれかにします", s)
	}
	return l, nil
}

// teeWriter は標準エラーとファイルの両方に書く。
// **ファイルに書けなくても標準エラーには出す**（io.MultiWriter は最初の失敗で止まる）
type teeWriter struct {
	console io.Writer
	file    io.Writer
}

func (t teeWriter) Write(p []byte) (int, error) {
	t.console.Write(p)
	if _, err := t.file.Write(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// setupLogging はログをファイル（dir。"-" なら書かない）と標準エラーへ出すようにする。
// slog の既定にするので、log.Printf や net/http の内部のエラーも同じところへ出る。
// 返す関数はファイルを閉じる
func setupLogging(dir string, level slog.Level) (string, func(), error) {
	opts := &slog.HandlerOptions{Level: level}
	if dir == "-" {
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, opts)))
		return "", func() {}, nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", nil, err
	}
	df, err := newDailyFile(abs, time.Now)
	if err != nil {
		return "", nil, fmt.Errorf("ログのディレクトリ %q に書けません: %w", dir, err)
	}
	// slog.SetDefault は log パッケージ（log.Printf / log.Fatal）の出力もこのハンドラへ回す
	slog.SetDefault(slog.New(slog.NewTextHandler(teeWriter{console: os.Stderr, file: df}, opts)))

	// 異常終了の出力（スタックトレース）は slog を通らないので、ファイルにも残す
	crash, err := os.OpenFile(filepath.Join(abs, "crash.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		if err := debug.SetCrashOutput(crash, debug.CrashOptions{}); err != nil {
			slog.Warn("異常終了の出力をファイルに残せません", "err", err)
		}
		crash.Close() // SetCrashOutput は複製を持つ
	} else {
		slog.Warn("crash.log を開けません", "err", err)
	}
	return abs, func() { df.Close() }, nil
}
