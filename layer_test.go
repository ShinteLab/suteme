package suteme

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
)

// ルートのファイルの層（AGENTS.md「ファイル構成」）。
//
// **下の層は上の層を参照しない。** いずれサブパッケージに切り出すための線引きで、
// 上向きの参照が 1 つでも入るとその境目で切れなくなる。同じパッケージの中なので
// コンパイラは止めてくれない。ここで止める。
//
// ファイルを足したら、ここにも足すこと（層の決まっていないファイルがあると落ちる）。
// AGENTS.md の表と食い違わせないこと。internal パッケージの窓口 `<pkg>_api.go` は公開 API の層に数える。
var fileLayers = map[string]string{

	"region.go": layerRegion,

	"classify.go": layerClassify,

	"detect.go":   layerDetect,
	"segment.go":  layerDetect,
	"validate.go": layerDetect,
	"unslip.go":   layerDetect,
	"visible.go":  layerDetect,
	"snapgrid.go": layerDetect,

	"predictor.go":    layerRecog,
	"label.go":        layerRecog,
	"trainingdata.go": layerRecog,
	"feature.go":      layerRecog,
	"knn.go":          layerRecog,
	"model.go":        layerRecog,
	"boardorient.go":  layerRecog,
	"recognize.go":    layerRecog,
	"orient.go":       layerRecog,

	"suteme.go":  layerAPI,
	"option.go":  layerAPI,
	"result.go":  layerAPI,
	"debug.go":   layerAPI,
	"komadai.go": layerAPI,
	"board.go":   layerAPI,
	"piece.go":   layerAPI,
	"analyze.go": layerAPI,
	"version.go": layerAPI,
	"embed.go":   layerAPI,
}

// pkgLayers は internal パッケージの層。ルートからの参照も、internal どうしの import も
// これで検査する（同じ層の中は自由）。パッケージを足したらここにも足すこと。
var pkgLayers = map[string]string{
	"fileio":    layerBase,
	"imaging":   layerBase,
	"region":    layerRegion,
	"classify":  layerClassify,
	"detect":    layerDetect,
	"recognize": layerRecog,
}

const (
	layerBase     = "下回り"
	layerRegion   = "盤の外枠"
	layerClassify = "分類"
	layerDetect   = "検出"
	layerRecog    = "認識"
	layerAPI      = "公開 API"
)

// layerAllows は層ごとに参照してよい層（自分の層は常によい）。
//
// 分類と検出は並びで、互いに参照しない（検出が要る盤の地色 `BoardColor` は盤の外枠に置く）。
// 認識は検出を参照してよい（`hiddenCells`）。
var layerAllows = map[string][]string{
	layerBase:     nil,
	layerRegion:   {layerBase},
	layerClassify: {layerRegion, layerBase},
	layerDetect:   {layerRegion, layerBase},
	layerRecog:    {layerClassify, layerDetect, layerRegion, layerBase},
	layerAPI:      {layerRecog, layerClassify, layerDetect, layerRegion, layerBase},
}

func TestLayers(t *testing.T) {
	refs, files := rootFileRefs(t)
	for _, f := range files {
		if _, ok := fileLayerOf(fileLayers, f); !ok {
			t.Errorf("%s の層が決まっていない（layer_test.go の fileLayers と AGENTS.md「ファイル構成」に足すこと）", f)
		}
	}
	have := map[string]bool{}
	for _, f := range files {
		have[f] = true
	}
	for f := range fileLayers {
		if !have[f] {
			t.Errorf("fileLayers の %s がもう無い（消すか名前を直すこと）", f)
		}
	}
	for _, v := range layerViolations(refs, fileLayers) {
		t.Error(v)
	}
	vs, err := internalImportViolations()
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		t.Error(v)
	}
}

// internalImportViolations は internal パッケージどうしの import を層で検査する。
func internalImportViolations() ([]string, error) {
	dirs, err := filepath.Glob(filepath.Join("internal", "*"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range dirs {
		from := filepath.Base(d)
		lf, ok := pkgLayers[from]
		if !ok {
			out = append(out, fmt.Sprintf("internal/%s の層が決まっていない（layer_test.go の pkgLayers に足すこと）", from))
			continue
		}
		paths, err := filepath.Glob(filepath.Join(d, "*.go"))
		if err != nil {
			return nil, err
		}
		for _, p := range paths {
			if strings.HasSuffix(p, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
			if err != nil {
				return nil, err
			}
			for _, im := range f.Imports {
				path := strings.Trim(im.Path.Value, `"`)
				if path == modulePath {
					out = append(out, fmt.Sprintf("internal/%s/%s がルートを import している", from, filepath.Base(p)))
					continue
				}
				to, ok := strings.CutPrefix(path, modulePath+"/internal/")
				if !ok {
					continue
				}
				lt, ok := pkgLayers[to]
				if !ok || lt == lf || layerAllowed(lf, lt) {
					continue
				}
				out = append(out, fmt.Sprintf("internal/%s/%s （%s）が internal/%s （%s）を import している",
					from, filepath.Base(p), lf, to, lt))
			}
		}
	}
	return out, nil
}

// TestLayersCatchUpward は検査そのものが上向きの参照を拾えることを確かめる
// （何も拾わない検査は、通っても約束を守っている証拠にならない）。
func TestLayersCatchUpward(t *testing.T) {
	refs, _ := rootFileRefs(t)
	m := map[string]string{}
	for f, l := range fileLayers {
		m[f] = l
	}
	// suteme.go を下回りに落とすと、認識や検出への参照が上向きになる
	m["suteme.go"] = layerBase
	vs := layerViolations(refs, m)
	if len(vs) == 0 {
		t.Fatal("suteme.go を下回りに置いても違反が出ない（検査が参照を拾えていない）")
	}
	found := false
	for _, v := range vs {
		if strings.HasPrefix(v, "suteme.go ") {
			found = true
		}
	}
	if !found {
		t.Errorf("suteme.go からの違反が無い: %v", vs)
	}
}

// fileRef はファイル from がファイル to の宣言 names を参照していること。
type fileRef struct {
	from, to string
	names    []string
}

var (
	rootRefsOnce  sync.Once
	rootRefs      []fileRef
	rootRefsFiles []string
	rootRefsErr   error
)

// rootFileRefs はルートのパッケージ（テストを除く）を型検査し、ファイルをまたぐ参照を返す。
// 参照先はパッケージ直下の宣言とメソッドだけ（ローカル変数・フィールドは数えない）。
func rootFileRefs(t *testing.T) ([]fileRef, []string) {
	t.Helper()
	rootRefsOnce.Do(func() {
		rootRefs, rootRefsFiles, rootRefsErr = collectFileRefs(".")
	})
	if rootRefsErr != nil {
		t.Fatal(rootRefsErr)
	}
	return rootRefs, rootRefsFiles
}

func collectFileRefs(dir string) ([]fileRef, []string, error) {
	fset := token.NewFileSet()
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, nil, err
	}
	var files []*ast.File
	var names []string
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, f)
		names = append(names, filepath.Base(p))
	}
	sort.Strings(names)

	// 依存（core/sfen・gobrain）はソースから型検査する（`go list` を使うのでモジュールの中で走らせる）
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}}
	pkg, err := conf.Check(modulePath, fset, files, info)
	if err != nil {
		return nil, nil, fmt.Errorf("型検査に失敗: %w", err)
	}

	type edge struct{ from, to string }
	seen := map[edge]map[string]bool{}
	for id, obj := range info.Uses {
		if obj == nil || obj.Pkg() == nil || !obj.Pos().IsValid() {
			continue
		}
		// internal パッケージの宣言は「internal/<pkg>」というファイルとして数える
		internalPkg, isInternal := strings.CutPrefix(obj.Pkg().Path(), modulePath+"/internal/")
		if obj.Pkg() != pkg && !isInternal {
			continue
		}
		name := obj.Name()
		switch o := obj.(type) {
		case *types.Var:
			if o.IsField() || o.Parent() != o.Pkg().Scope() {
				continue
			}
		case *types.TypeName, *types.Const:
			if o.Parent() != o.Pkg().Scope() {
				continue
			}
		case *types.Func:
			if recv := o.Type().(*types.Signature).Recv(); recv != nil {
				rt := recv.Type()
				if p, ok := rt.(*types.Pointer); ok {
					rt = p.Elem()
				}
				if n, ok := rt.(*types.Named); ok {
					name = n.Obj().Name() + "." + name
				}
			}
		default:
			continue
		}
		from := filepath.Base(fset.Position(id.Pos()).Filename)
		to := filepath.Base(fset.Position(obj.Pos()).Filename)
		if isInternal {
			to = "internal/" + internalPkg
		}
		if from == to {
			continue
		}
		e := edge{from, to}
		if seen[e] == nil {
			seen[e] = map[string]bool{}
		}
		seen[e][name] = true
	}

	refs := make([]fileRef, 0, len(seen))
	for e, ns := range seen {
		r := fileRef{from: e.from, to: e.to}
		for n := range ns {
			r.names = append(r.names, n)
		}
		sort.Strings(r.names)
		refs = append(refs, r)
	}
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].from != refs[j].from {
			return refs[i].from < refs[j].from
		}
		return refs[i].to < refs[j].to
	})
	return refs, names, nil
}

// layerViolations は layers の割り当てで、参照してはいけない層への参照を返す。
// 層の決まっていないファイルは数えない（TestLayers が別に落とす）。
func layerViolations(refs []fileRef, layers map[string]string) []string {
	var out []string
	for _, r := range refs {
		lf, okf := fileLayerOf(layers, r.from)
		lt, okt := fileLayerOf(layers, r.to)
		if !okf || !okt || lf == lt {
			continue
		}
		if !layerAllowed(lf, lt) {
			out = append(out, fmt.Sprintf("%s （%s）が %s （%s）を参照している: %s",
				r.from, lf, r.to, lt, strings.Join(r.names, " ")))
		}
	}
	return out
}

const modulePath = "github.com/ShinteLab/suteme"

// fileLayerOf はルートのファイル（窓口 `<pkg>_api.go` は公開 API）か「internal/<pkg>」の層を返す。
func fileLayerOf(layers map[string]string, name string) (string, bool) {
	if p, ok := strings.CutPrefix(name, "internal/"); ok {
		l, ok := pkgLayers[p]
		return l, ok
	}
	if strings.HasSuffix(name, "_api.go") {
		return layerAPI, true
	}
	l, ok := layers[name]
	return l, ok
}

// layerAllowed は層 from が層 to を参照してよいか（同じ層は呼ぶ側で除く）。
func layerAllowed(from, to string) bool {
	for _, a := range layerAllows[from] {
		if a == to {
			return true
		}
	}
	return false
}
