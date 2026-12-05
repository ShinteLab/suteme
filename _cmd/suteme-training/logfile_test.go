package main

import (
	"bytes"
	"errors"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

// TestDailyFileRotates は日付が変わると次のファイルへ移り、前のファイルに追記しないことを確かめる
func TestDailyFileRotates(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 6, 23, 59, 0, 0, time.Local)
	d, err := newDailyFile(filepath.Join(dir, "logs"), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	d.Write([]byte("a\n"))
	now = now.Add(2 * time.Minute) // 12/7 へ
	d.Write([]byte("b\n"))
	now = now.Add(time.Hour)
	d.Write([]byte("c\n"))

	read := func(day string) string {
		b, err := os.ReadFile(filepath.Join(dir, "logs", logFilePrefix+day+".log"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := read("2026-12-06"); got != "a\n" {
		t.Errorf("12/6 のファイル = %q", got)
	}
	if got := read("2026-12-07"); got != "b\nc\n" {
		t.Errorf("12/7 のファイル = %q", got)
	}
}

// TestDailyFileAppends は起動し直しても同じ日のファイルに追記することを確かめる（消さない）
func TestDailyFileAppends(t *testing.T) {
	dir := t.TempDir()
	now := func() time.Time { return time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local) }
	for _, s := range []string{"1\n", "2\n"} {
		d, err := newDailyFile(dir, now)
		if err != nil {
			t.Fatal(err)
		}
		d.Write([]byte(s))
		d.Close()
	}
	b, _ := os.ReadFile(filepath.Join(dir, logFilePrefix+"2026-12-06.log"))
	if string(b) != "1\n2\n" {
		t.Errorf("追記されていない: %q", b)
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

// TestTeeWriterKeepsConsole はファイルに書けなくても標準エラーには出すことを確かめる
func TestTeeWriterKeepsConsole(t *testing.T) {
	var console bytes.Buffer
	w := teeWriter{console: &console, file: failWriter{}}
	if _, err := w.Write([]byte("x")); err == nil {
		t.Error("ファイルの失敗が返らない")
	}
	if console.String() != "x" {
		t.Errorf("コンソールに出ていない: %q", console.String())
	}
}

func TestParseLogLevel(t *testing.T) {
	for in, want := range map[string]slog.Level{"debug": slog.LevelDebug, "info": slog.LevelInfo, "WARN": slog.LevelWarn, "error": slog.LevelError} {
		got, err := parseLogLevel(in)
		if err != nil || got != want {
			t.Errorf("parseLogLevel(%q) = %v, %v", in, got, err)
		}
	}
	if _, err := parseLogLevel("verbose"); err == nil {
		t.Error("知らないレベルを受けた")
	}
}

// TestSetupLoggingWritesFile は slog と log パッケージの出力がファイルに入り、
// レベルより下は入らないことを確かめる
func TestSetupLoggingWritesFile(t *testing.T) {
	prev := slog.Default()
	dir := t.TempDir()
	at, closeLog, err := setupLogging(filepath.Join(dir, "logs"), slog.LevelInfo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		closeLog()
		debug.SetCrashOutput(nil, debug.CrashOptions{}) // crash.log の複製を手放す（一時ディレクトリを消せるように）
		slog.SetDefault(prev)
		log.SetOutput(os.Stderr)
	})

	slog.Info("学習", "entries", 252)
	slog.Debug("見えないはず")
	log.Printf("log パッケージから")

	b, err := os.ReadFile(filepath.Join(at, logFilePrefix+time.Now().Format("2006-01-02")+".log"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{"msg=学習 entries=252", "log パッケージから"} {
		if !strings.Contains(s, want) {
			t.Errorf("ファイルに %q が無い:\n%s", want, s)
		}
	}
	if strings.Contains(s, "見えないはず") {
		t.Error("info より下のレベルが書かれた")
	}
	if _, err := os.Stat(filepath.Join(at, "crash.log")); err != nil {
		t.Errorf("crash.log が無い: %v", err)
	}
}
