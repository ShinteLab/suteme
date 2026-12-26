//go:build ignore

// licenses.go は、できた exe に入っているもののライセンス表記を 1 つのテキストにまとめる。
// build.go の dist が呼び、配る zip に THIRD_PARTY_LICENSES.txt として入れる。
//
//	go run ./_cmd/licenses.go -pkg ./_cmd/suteme-training -exe <exe> [-out <ファイル>]
//
// ikkyoku の同じ名前のファイルから、npm とアイコンの分を除いたもの（画面は 1 枚の HTML で、npm を使っていない）。
// リポジトリのルートで動かす。標準ライブラリだけで書く（go run で動くので、モジュールの依存を増やさない）。
//
// 何が入っているかは **exe のビルド情報から読む**（ビルドのタグと OS も）。一覧を手で持たないので、依存を足しても
// 上げてもここは直さなくてよい。直すのは、ライセンスの文がどこにも付いていない依存が増えたときだけで、止まって知らせる。
//
// 集めるもの:
//   - Go のパッケージごとに、そのフォルダからモジュールのルートまでにあるライセンスのファイル
//   - ソースの先頭などに、許諾の文ごと書かれているもの（ほかから取り込んだコード）
//   - どこにも文が付いていないもの（_cmd/licenses/*.txt。下の extras）
package main

import (
	"bytes"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ownModules は自分たちのモジュール。suteme の LICENSE と同じ権利者・同じ MIT なので、ファイルが無くても止めない。
// （ほかから持ち込んだもののライセンスが中にあれば、ほかと同じように集める。core/web の OFL.txt など）
var ownModules = []string{"github.com/ShinteLab/"}

// extras は、使っているのに許諾の文がどこにも付いてこないもの。文は元のリポジトリから写して _cmd/licenses/ に置く
var extras = []struct {
	name string // 表記に出す名前
	file string // _cmd/licenses/ の中のファイル
	pkg  string // この Go のパッケージが exe に入っているときだけ載せる
}{
	// Go の math の元になった C のコード
	{name: "FreeBSD msun / fdlibm (in the Go standard library)", file: "fdlibm.txt", pkg: "math"},
}

// mustHave は、無くなったら止めるもの（パッケージ → そのフォルダにあるはずのファイル）。
// ⚠️ 自分たちのモジュールはファイルが無くても止めないので、駒の字（OFL）の表記はここで守る
var mustHave = map[string]string{"github.com/ShinteLab/core/web": "OFL.txt"}

// skipFiles は、名前は合うが exe に入っていないものの表記（パスの終わり）
var skipFiles = []string{
	"/crypto/internal/boring/LICENSE", // BoringCrypto。GOEXPERIMENT=boringcrypto で作ったときだけ入る
}

func skip(file string) bool {
	for _, s := range skipFiles {
		if strings.HasSuffix(filepath.ToSlash(file), s) {
			return true
		}
	}
	return false
}

type pkg struct {
	ImportPath string
	Dir        string
	Standard   bool
	Module     *struct{ Path, Version, Dir string }
	GoFiles    []string
	SFiles     []string
}

// notice は表記 1 つ。同じ文のものは names にまとめる
type notice struct {
	names []string
	text  string
}

type notices struct {
	list []*notice
	byID map[string]*notice
}

func (n *notices) add(name, text string) {
	text = strings.Trim(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	id := strings.Join(strings.Fields(text), " ")
	x := n.byID[id]
	if x == nil {
		x = &notice{text: text}
		n.byID[id] = x
		n.list = append(n.list, x)
	}
	for _, s := range x.names {
		if s == name {
			return
		}
	}
	x.names = append(x.names, name)
}

func main() {
	target := flag.String("pkg", "./_cmd/suteme-training", "the package the executable was built from")
	exe := flag.String("exe", "", "the built executable")
	out := flag.String("out", "", "file to write (default: standard output)")
	flag.Parse()
	text, err := collect(*target, *exe)
	if err == nil && *out != "" {
		err = os.WriteFile(*out, text, 0644)
	} else if err == nil {
		_, err = os.Stdout.Write(text)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "licenses:", err)
		os.Exit(1)
	}
}

func collect(target, exe string) ([]byte, error) {
	info, err := buildinfo.ReadFile(exe)
	if err != nil {
		return nil, err
	}
	pkgs, err := listPackages(target, info)
	if err != nil {
		return nil, err
	}

	all := &notices{byID: map[string]*notice{}}
	var missing []string
	have := map[string]bool{} // ルートにライセンスのファイルがあるモジュール
	inExe := map[string]*pkg{}
	modDir := map[string]string{}
	goroot := ""
	goVersion, _, _ := strings.Cut(info.GoVersion, "-X:") // go1.27.0-X:nodwarf5 のような、組み立てのときの印を落とす
	for _, p := range pkgs {
		inExe[p.ImportPath] = p
		name, root := "Go standard library "+goVersion, ""
		if p.Module != nil {
			name, root = strings.TrimSpace(p.Module.Path+" "+p.Module.Version), p.Module.Dir
			modDir[p.Module.Path] = root
		} else {
			if goroot == "" {
				if goroot, err = goEnv("GOROOT"); err != nil {
					return nil, err
				}
			}
			root = goroot
		}
		files, err := licenseFiles(p.Dir, root)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if p.Module != nil && p.Module.Path == info.Main.Path && filepath.Dir(f) == filepath.Clean(root) {
				continue // zip の LICENSE.txt がこれ
			}
			b, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			all.add(label(name, root, f), string(b))
			// 中のフォルダにあるのは取り込んだコードのもの。モジュール自身の分はルートに要る
			if p.Module != nil && filepath.Dir(f) == filepath.Clean(root) {
				have[p.Module.Path] = true
			}
		}
		for _, f := range append(p.GoFiles, p.SFiles...) {
			b, err := os.ReadFile(filepath.Join(p.Dir, f))
			if err != nil {
				return nil, err
			}
			for _, c := range grants(b) {
				all.add(label(name, root, filepath.Join(p.Dir, f)), c)
			}
		}
	}
	for m := range modDir {
		if !have[m] && !own(m) && m != info.Main.Path {
			missing = append(missing, "Go module "+m+": no license file in it")
		}
	}
	for p, f := range mustHave {
		if inExe[p] != nil && !exists(filepath.Join(inExe[p].Dir, f)) {
			missing = append(missing, p+": "+f+" is gone")
		}
	}

	for _, e := range extras {
		if inExe[e.pkg] == nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("_cmd", "licenses", e.file))
		if err != nil {
			return nil, err
		}
		all.add(e.name, string(b))
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, fmt.Errorf("no license text for these. Copy it from the project into _cmd/licenses/ and list it in extras (_cmd/licenses.go):\n  %s",
			strings.Join(missing, "\n  "))
	}
	return render(all), nil
}

// listPackages は exe に入っている Go のパッケージを、exe を作ったときと同じタグと OS で並べる。
// exe のビルド情報にあるモジュールが全部、同じ版で出てくることまで確かめる（古い exe や、go.work を置いたままの食い違いに気づく）
func listPackages(target string, info *buildinfo.BuildInfo) ([]*pkg, error) {
	args := []string{"list", "-deps", "-json=ImportPath,Dir,Standard,Module,GoFiles,SFiles"}
	env := os.Environ()
	tags := "" // exe にタグが無ければ空で渡す（手元の GOFLAGS のタグを持ち込まない）
	for _, s := range info.Settings {
		switch s.Key {
		case "-tags":
			tags = s.Value
		case "GOOS", "GOARCH", "CGO_ENABLED":
			env = append(env, s.Key+"="+s.Value)
		}
	}
	cmd := exec.Command("go", append(args, "-tags="+tags, target)...)
	cmd.Env, cmd.Stderr = env, os.Stderr
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	var pkgs []*pkg
	versions := map[string]string{}
	for dec := json.NewDecoder(bytes.NewReader(b)); ; {
		p := &pkg{}
		if err := dec.Decode(p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, err
		}
		pkgs = append(pkgs, p)
		if p.Module != nil {
			versions[p.Module.Path] = p.Module.Version
		}
	}
	for _, d := range info.Deps {
		if v, ok := versions[d.Path]; !ok || v != d.Version {
			return nil, fmt.Errorf("the executable has %s %s, but the source has %q. Build it again", d.Path, d.Version, v)
		}
	}
	return pkgs, nil
}

func goEnv(key string) (string, error) {
	b, err := exec.Command("go", "env", key).Output()
	return strings.TrimSpace(string(b)), err
}

// label は表記の見出し。ルートの LICENSE 以外は、どのファイルから取ったかも添える
func label(name, root, file string) string {
	rel, err := filepath.Rel(root, file)
	if err != nil || strings.EqualFold(rel, "LICENSE") {
		return name
	}
	return name + " (" + filepath.ToSlash(rel) + ")"
}

func own(module string) bool {
	for _, m := range ownModules {
		if module == m || (strings.HasSuffix(m, "/") && strings.HasPrefix(module, m)) {
			return true
		}
	}
	return false
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

var licenseName = regexp.MustCompile(`(?i)(licen[sc]e|^(un)?copying|^notice|^copyright|^ofl)`)

// licenseFiles は dir から root までの各フォルダにあるライセンスのファイル
func licenseFiles(dir, root string) ([]string, error) {
	var files []string
	for {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if e.IsDir() || skip(filepath.Join(dir, e.Name())) || !licenseName.MatchString(e.Name()) ||
				ext == ".go" || ext == ".js" || ext == ".ts" || ext == ".json" {
				continue
			}
			files = append(files, filepath.Join(dir, e.Name()))
		}
		up := filepath.Dir(dir)
		if filepath.Clean(dir) == filepath.Clean(root) || up == dir {
			return files, nil
		}
		dir = up
	}
}

var (
	comment   = regexp.MustCompile(`(?s)/\*.*?\*/|(?m:(?:^[ \t]*//[^\n]*\n)+)`)
	copyright = regexp.MustCompile(`(?i)copyright`)
	grant     = regexp.MustCompile(`(?i)permission\s+is\s+hereby\s+granted|redistribution\s+and\s+use\s+in\s+source`)
	marks     = regexp.MustCompile(`(?m)^[ \t]*(?://|/\*+|\*+/|\*)?[ \t]?`)
)

// grants は、ソースの注釈のうち、権利者と許諾の文がそろっているもの（ほかから取り込んだコードの表記）
func grants(src []byte) []string {
	var out []string
	src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	if !grant.Match(plain(src)) {
		return nil
	}
	for _, c := range comment.FindAll(src, -1) {
		if p := plain(c); copyright.Match(p) && grant.Match(p) {
			s := strings.TrimSuffix(strings.TrimSpace(string(p)), "*/")
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func plain(b []byte) []byte { return marks.ReplaceAll(b, nil) }

func render(all *notices) []byte {
	for _, n := range all.list {
		sort.Strings(n.names)
	}
	sort.SliceStable(all.list, func(i, j int) bool { return all.list[i].names[0] < all.list[j].names[0] })
	var b bytes.Buffer
	b.WriteString(`suteme-training に含まれる第三者のソフトウェアとフォントのライセンス
Third-party software and fonts included in suteme-training

suteme-training 自体のライセンスは LICENSE.txt（MIT License）です。
github.com/ShinteLab/ のライブラリも、同じ権利者の MIT License です。
The license of suteme-training itself is in LICENSE.txt. The github.com/ShinteLab/
libraries are by the same author, under the MIT License.

`)
	for i, n := range all.list {
		for j, s := range n.names {
			if j == 0 {
				fmt.Fprintf(&b, "%4d. %s\n", i+1, s)
			} else {
				fmt.Fprintf(&b, "      %s\n", s)
			}
		}
	}
	for i, n := range all.list {
		fmt.Fprintf(&b, "\n%s\n%d. %s\n%s\n\n%s\n", strings.Repeat("=", 78), i+1,
			strings.Join(n.names, "\n   "), strings.Repeat("-", 78), n.text)
	}
	return b.Bytes()
}
