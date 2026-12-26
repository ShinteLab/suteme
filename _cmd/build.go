//go:build ignore

// build.go は suteme の版上げとリリース（コミット・タグ打ち）を 1 本にまとめたもの（wails3 スキルの標準の形）。
// リポジトリルートに移ってから動くので、どこから呼んでもよい。
//
//	go run ./_cmd/build.go version           今の版（-next: 次の版、-all: タグの有無と versionup で上がる先）
//	go run ./_cmd/build.go versionup         版を上げてコミットする（v+今の版のタグがあれば patch +1、無ければ今の版のまま。タグは打たない）
//	go run ./_cmd/build.go versionup minor   minor を上げる（major・1.2.3 も。patch は引数なしと同じ）
//	go run ./_cmd/build.go check             リリースしてよい状態か（go.mod に replace が無い・go build ./... が通る）
//	go run ./_cmd/build.go deploy            リリース: check -> versionup -> v+版のタグ（minor・major・1.2.3 も。push しない）
//	go run ./_cmd/build.go dist              配る zip を _dist/ に作る（学習ツール。-starter <ディレクトリ> で入門用モデルの zip も）
//
// ひな形（templates/build.go）との違い。suteme はライブラリで、Wails のアプリもビルド情報のファイルも無い:
//   - 版は versionFile の 1 行だけで、ほかのファイルへ写さない。sync・install・audit・ldflags は無い
//   - deploy はビルドしたものをどこにもコピーしない。使う側はタグの版を go get する
//   - dist が作るのは学習ツール（_cmd/suteme-training）と入門用モデルの zip（下の「dist」）
//   - check は go.mod と go build を見る。deploy は版を書き換える前に check を通す（失敗しても何も残らない）
//   - 直前のリリースのあと何もコミットしていなければ、引数なしでは版を上げない
//
// push はしない。proxy.golang.org は「無い」を覚えるので、使う側が取りに行くのは push を確かめてから
// （親の AGENTS.md）。deploy は最後に push のコマンドを表示する。
//
// 標準ライブラリだけで書く（go run で動かすので、モジュールの依存を増やさない）。

package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const (
	// 版の唯一の正（ルートの version.go が埋め込む）
	versionFile = "_cmd/version"
	// コミットのメッセージに使う名前
	repoName = "suteme"
	// 版上げのコミットのメッセージ。%[1]s が repoName、%[2]s が版
	commitMessage = "chore: %[1]s %[2]s"
	// 版上げのコミットの 2 段落目（空なら付けない）
	commitTrailer = "Glory to mankind."
	// dist の zip の置き場所。⚠️ dist/ にしない（配布用の書き出し = 手元の局面から作ったモデルの既定の行き先なので、
	// 配ってよい zip と配ってはいけないモデルが並んでしまう）
	distDir = "_dist"
)

const usage = `usage: go run ./_cmd/build.go <command> [args]

commands:
  version [-next|-all]            print the current version (-next: next version, -all: tag status and where versionup goes)
  versionup [minor|major|X.Y.Z]   bump the version and commit (no argument: patch +1 if released; no tag)
  check                           check that go.mod has no replace and go build ./... passes
  deploy [minor|major|X.Y.Z]      check -> versionup -> tag v+version (does not push)
  dist [-starter dir]             make the release zips in _dist/ (suteme-training, and the starter model in dir)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err := toRoot(); err != nil {
		fail(err)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "version":
		err = cmdVersion(args)
	case "versionup":
		err = cmdVersionup(args)
	case "check":
		err = cmdCheck(args)
	case "deploy":
		err = cmdDeploy(args)
	case "dist":
		err = cmdDist(args)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		err = fmt.Errorf("unknown command: %s", cmd)
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "build.go: %v\n", err)
	os.Exit(1)
}

// toRoot はリポジトリルートに移る（versionFile などはルートからの相対）
func toRoot() error {
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return fmt.Errorf("run this inside a git repository: %w", err)
	}
	return os.Chdir(strings.TrimSpace(string(out)))
}

// parseArgs はフラグを読み、残りの引数が max 個までか確かめる
func parseArgs(fl *flag.FlagSet, args []string, max int) error {
	fl.Parse(args)
	if fl.NArg() > max {
		return fmt.Errorf("%s: extra arguments: %s", fl.Name(), strings.Join(fl.Args()[max:], " "))
	}
	return nil
}

// ---------------------------------------------------------------------------
// version

func cmdVersion(args []string) error {
	fl := flag.NewFlagSet("version", flag.ExitOnError)
	next := fl.Bool("next", false, "print the next version (patch +1 if tag v+current exists, otherwise the current one)")
	all := fl.Bool("all", false, "print the current version, tag status and where versionup goes")
	if err := parseArgs(fl, args, 0); err != nil {
		return err
	}
	v, err := currentVersion()
	if err != nil {
		return err
	}
	if *all {
		return printVersionAll(v)
	}
	if *next {
		if v, err = nextVersion(v); err != nil {
			return err
		}
	}
	fmt.Println(v)
	return nil
}

// printVersionAll は今の版の状態と、versionup で上がる先を出す
func printVersionAll(v ver) error {
	tagged, err := tagExists(v)
	if err != nil {
		return err
	}
	next, err := nextVersion(v)
	if err != nil {
		return err
	}
	out, err := exec.Command("git", "tag", "--list", "v*", "--sort=-v:refname").Output()
	if err != nil {
		return err
	}
	last := "-"
	for _, t := range strings.Fields(string(out)) {
		if _, err := parseVer(t); err == nil {
			last = t
			break
		}
	}

	state := "unreleased"
	if tagged {
		state = "released"
	}
	fmt.Printf("current:          %s (%s)\n", v, state)
	fmt.Printf("released:        %s\n", last)
	fmt.Printf("versionup:        %s\n", next)
	fmt.Printf("versionup minor:  %s\n", v.addMinor())
	fmt.Printf("versionup major:  %s\n", v.addMajor())
	return nil
}

// ---------------------------------------------------------------------------
// versionup

func cmdVersionup(args []string) error {
	fl := flag.NewFlagSet("versionup", flag.ExitOnError)
	if err := parseArgs(fl, args, 1); err != nil {
		return err
	}
	// 書きかけの版をコミットに巻き込まない
	if st, err := dirty(versionFile); err != nil {
		return err
	} else if st != "" {
		return fmt.Errorf("%s has uncommitted changes. Commit or revert it first", versionFile)
	}
	now, to, err := decide(fl.Arg(0))
	if err != nil || to == nil {
		return err
	}
	if err := writeAndCommit(now, *to); err != nil {
		return err
	}
	fmt.Printf("tag: skipped (deploy tags v%s)\n", to)
	return nil
}

// decide は今の版と、上げる先の版を返す。上げるものが無ければ nil。
// arg は ""・patch（リリース済みなら patch +1、まだなら今の版のまま）・minor・major・X.Y.Z
func decide(arg string) (now ver, to *ver, err error) {
	if now, err = currentVersion(); err != nil {
		return now, nil, err
	}
	var v ver
	switch arg {
	case "", "patch":
		// 直前のリリースのあと何もコミットしていないなら、同じ中身で patch だけ上がるので止める
		if at, err := tagsAtHead(); err != nil {
			return now, nil, err
		} else if at["v"+now.String()] {
			fmt.Printf("nothing to release: v%s is at HEAD\n", now)
			return now, nil, nil
		}
		if v, err = nextVersion(now); err != nil {
			return now, nil, err
		}
	case "minor":
		v = now.addMinor()
	case "major":
		v = now.addMajor()
	default:
		if v, err = parseVer(arg); err != nil {
			return now, nil, err
		}
	}
	// 上げた先のタグがもうあるなら、versionFile とタグがずれている
	if exists, err := tagExists(v); err != nil {
		return now, nil, err
	} else if exists {
		return now, nil, fmt.Errorf("tag v%s already exists; give a version (X.Y.Z)", v)
	}
	return now, &v, nil
}

// writeAndCommit は版を書き、versionFile だけをコミットする（ステージ済みのほかの変更は巻き込まない）
func writeAndCommit(now, to ver) error {
	fmt.Printf("version: %s -> %s\n", now, to)
	if to == now {
		fmt.Println("version: no changes")
		return nil
	}
	if err := os.WriteFile(versionFile, []byte(to.String()+"\n"), 0644); err != nil {
		return err
	}
	cmd := []string{"commit", "-m", fmt.Sprintf(commitMessage, repoName, to)}
	if commitTrailer != "" {
		cmd = append(cmd, "-m", commitTrailer)
	}
	return run("git", append(cmd, "--", versionFile)...)
}

// ---------------------------------------------------------------------------
// check

func cmdCheck(args []string) error {
	fl := flag.NewFlagSet("check", flag.ExitOnError)
	if err := parseArgs(fl, args, 0); err != nil {
		return err
	}
	return check()
}

// check はリリースしてよい状態かを見る。
// replace を残したままタグを打つと、replace と仮の版を持ったモジュールが配られる（親の AGENTS.md。2026-10-05）
func check() error {
	out, err := exec.Command("go", "mod", "edit", "-json").Output()
	if err != nil {
		return fmt.Errorf("go mod edit -json: %w", err)
	}
	// replace が無ければ JSON に "Replace" のキーが出ない
	if bytes.Contains(out, []byte(`"Replace":`)) {
		return errors.New("go.mod has a replace directive. Remove it before releasing")
	}
	if err := run("go", "build", "./..."); err != nil {
		return err
	}
	fmt.Println("check: ok")
	return nil
}

// ---------------------------------------------------------------------------
// deploy

// cmdDeploy はリリースする。タグは最後に打つので、途中で失敗してもタグは残らない。
// 引数なしでもう一度動かせば、同じ版のままやり直せる
func cmdDeploy(args []string) error {
	fl := flag.NewFlagSet("deploy", flag.ExitOnError)
	if err := parseArgs(fl, args, 1); err != nil {
		return err
	}
	// check で見たものとタグを打つコミットの中身をそろえる
	if st, err := dirty("."); err != nil {
		return err
	} else if st != "" {
		return fmt.Errorf("there are uncommitted changes. Commit or revert them first (so the tagged commit matches what was checked):\n%s", st)
	}
	now, to, err := decide(fl.Arg(0))
	if err != nil || to == nil {
		return err
	}
	if err := check(); err != nil {
		return err
	}
	if err := writeAndCommit(now, *to); err != nil {
		return err
	}
	tag := "v" + to.String()
	if err := run("git", "tag", tag); err != nil {
		return err
	}
	fmt.Println("deploy:", tag)

	branch, err := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil {
		return fmt.Errorf("git rev-parse: %w", err)
	}
	fmt.Printf("not pushed. To publish:\n  git push origin %s %s\n", strings.TrimSpace(string(branch)), tag)
	return nil
}

// ---------------------------------------------------------------------------
// dist

// cmdDist は配る zip を作る。
//
//   - suteme-training-<版>_<OS>_<CPU>.zip … 学習ツールの exe・使い方・ライセンス表記
//   - suteme-starter-<版>.zip … -starter の入門用モデル（`suteme-training -export-starter -gzip -out` の書き出し先）
//
// 入門用モデルは、できた exe 自身に確かめさせる（-check-starter。描いた盤だけのものでなければ止まる）。
// **全部を確かめてから zip を書く**ので、途中で止まったときに片方だけできることは無い。
// HEAD がその版のタグでないか、未コミットの変更があれば、名前に -dev を付ける（タグの中身と違うものを、その版として配らない）
func cmdDist(args []string) error {
	fl := flag.NewFlagSet("dist", flag.ExitOnError)
	starter := fl.String("starter", "", "directory written by suteme-training -export-starter")
	if err := parseArgs(fl, args, 0); err != nil {
		return err
	}
	v, err := distVersion()
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "suteme-dist-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	const tool, toolPkg = "suteme-training", "./_cmd/suteme-training"
	exe := filepath.Join(tmp, tool)
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if err := buildTool(exe, toolPkg); err != nil {
		return err
	}
	notices := filepath.Join(tmp, "THIRD_PARTY_LICENSES.txt")
	if err := run("go", "run", "./_cmd/licenses.go", "-pkg", toolPkg, "-exe", exe, "-out", notices); err != nil {
		return err
	}
	zips := []zipFile{{
		name: fmt.Sprintf("%s-%s_%s_%s.zip", tool, v, runtime.GOOS, runtime.GOARCH),
		files: []zipEntry{
			{filepath.Base(exe), exe},
			{"README.txt", "_cmd/release/suteme-training.txt"},
			{"LICENSE.txt", "LICENSE"},
			{"THIRD_PARTY_LICENSES.txt", notices},
		},
	}}

	if *starter != "" {
		// 確かめた後に中身が変わっても混ざらないよう、写したものを確かめて、それを入れる
		model := filepath.Join(tmp, "starter")
		if err := os.CopyFS(model, os.DirFS(*starter)); err != nil {
			return err
		}
		if err := run(exe, "-check-starter", model); err != nil {
			return err
		}
		z := zipFile{name: fmt.Sprintf("suteme-starter-%s.zip", v), files: []zipEntry{
			{"README.txt", "_cmd/release/suteme-starter.txt"},
			{"LICENSE.txt", "LICENSE"},
		}}
		entries, err := os.ReadDir(model)
		if err != nil {
			return err
		}
		for _, e := range entries {
			z.files = append(z.files, zipEntry{"starter/" + e.Name(), filepath.Join(model, e.Name())})
		}
		zips = append(zips, z)
	}

	if err := os.MkdirAll(distDir, 0755); err != nil {
		return err
	}
	for _, z := range zips {
		path := filepath.Join(distDir, z.name)
		if err := z.write(path); err != nil {
			os.Remove(path)
			return err
		}
		fmt.Println("dist:", path)
	}
	if *starter == "" {
		fmt.Println("dist: no starter model (give -starter <dir> to make its zip)")
	}
	return nil
}

// distVersion は zip の名前に付ける版。今のコミットがその版のタグそのものでなければ -dev を付ける
func distVersion() (string, error) {
	v, err := currentVersion()
	if err != nil {
		return "", err
	}
	at, err := tagsAtHead()
	if err != nil {
		return "", err
	}
	st, err := dirty(".")
	if err != nil {
		return "", err
	}
	if at["v"+v.String()] && st == "" {
		return v.String(), nil
	}
	fmt.Printf("dist: this is not v%s itself (HEAD is not the tag, or there are uncommitted changes); the zips are named -dev\n", v)
	return v.String() + "-dev", nil
}

// buildTool は配る exe を作る。
//
// ⚠️ **手元のフォルダの名前や設定を exe に残さない。** -trimpath を付けないとソースの場所が、cgo を切らないと
// 環境変数の CGO_LDFLAGS などが、-tags を空で渡さないと GOFLAGS（`go env -w` で書いたものも）のタグが、
// そのままビルド情報に入る
func buildTool(exe, pkg string) error {
	cmd := exec.Command("go", "build", "-trimpath", "-tags=", "-ldflags=-s -w", "-o", exe, pkg)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	fmt.Println(">", strings.Join(cmd.Args, " "))
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go build: %w", err)
	}
	return nil
}

type zipEntry struct{ name, path string }

type zipFile struct {
	name  string
	files []zipEntry
}

func (z zipFile) write(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	for _, e := range z.files {
		if err = addToZip(zw, e); err != nil {
			break
		}
	}
	return errors.Join(err, zw.Close(), f.Close())
}

func addToZip(zw *zip.Writer, e zipEntry) error {
	src, err := os.Open(e.path)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	h, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	h.Name, h.Method = e.name, zip.Deflate
	w, err := zw.CreateHeader(h)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, src)
	return err
}

// ---------------------------------------------------------------------------
// 版の計算

type ver struct{ major, minor, patch int }

func (v ver) String() string { return fmt.Sprintf("%d.%d.%d", v.major, v.minor, v.patch) }
func (v ver) addPatch() ver  { return ver{v.major, v.minor, v.patch + 1} }
func (v ver) addMinor() ver  { return ver{v.major, v.minor + 1, 0} }
func (v ver) addMajor() ver  { return ver{v.major + 1, 0, 0} }

func parseVer(s string) (ver, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return ver{}, fmt.Errorf("version must be X.Y.Z: %q", s)
	}
	var n [3]int
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 {
			return ver{}, fmt.Errorf("version must be X.Y.Z: %q", s)
		}
		n[i] = x
	}
	return ver{n[0], n[1], n[2]}, nil
}

func currentVersion() (ver, error) {
	b, err := os.ReadFile(versionFile)
	if err != nil {
		return ver{}, err
	}
	v, err := parseVer(string(b))
	if err != nil {
		return ver{}, fmt.Errorf("%s: %w", versionFile, err)
	}
	return v, nil
}

// nextVersion は、v+今の版のタグがあれば（= リリース済み）patch +1、無ければ今の版のまま
func nextVersion(now ver) (ver, error) {
	exists, err := tagExists(now)
	if err != nil || !exists {
		return now, err
	}
	return now.addPatch(), nil
}

func tagExists(v ver) (bool, error) {
	tag := "v" + v.String()
	out, err := exec.Command("git", "tag", "--list", tag).Output()
	if err != nil {
		return false, fmt.Errorf("git tag --list %s: %w", tag, err)
	}
	return strings.TrimSpace(string(out)) == tag, nil
}

// tagsAtHead は HEAD に打ってあるタグ
func tagsAtHead() (map[string]bool, error) {
	out, err := exec.Command("git", "tag", "--points-at", "HEAD").Output()
	if err != nil {
		return nil, fmt.Errorf("git tag --points-at HEAD: %w", err)
	}
	set := map[string]bool{}
	for _, t := range strings.Fields(string(out)) {
		set[t] = true
	}
	return set, nil
}

// ---------------------------------------------------------------------------
// 補助

// dirty は path の下の、追跡しているファイルの未コミットの変更（git status の形。無ければ空）
func dirty(path string) (string, error) {
	out, err := exec.Command("git", "status", "--porcelain", "--untracked-files=no", "--", path).Output()
	if err != nil {
		return "", fmt.Errorf("git status: %w", err)
	}
	return strings.TrimRight(string(out), "\n"), nil
}

// run はコマンドを動かし、出力をそのまま流す
func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	fmt.Println(">", name, strings.Join(args, " "))
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}
