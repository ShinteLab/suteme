package training

import (
	"bytes"
	"encoding/gob"
	"encoding/json"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/ShinteLab/suteme/internal/recognize"
	"github.com/goml/gobrain"
)

// TestGobrainTrainEpochwiseMatches は、gobrain の Train を 1 エポックずつ呼んでも
// 一度に呼んだのと同じ重みになることを確かめる（TrainWithProgress の前提）
func TestGobrainTrainEpochwiseMatches(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	patterns := make([][][]float64, 20)
	for i := range patterns {
		in := make([]float64, 8)
		for k := range in {
			in[k] = r.Float64()*2 - 1
		}
		out := make([]float64, 3)
		out[r.Intn(3)] = 1
		patterns[i] = [][]float64{in, out}
	}

	a := &gobrain.FeedForward{}
	a.Init(8, 4, 3)
	// 重みの初期値は乱数なので、同じ状態の網をもう 1 つ写して作る
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(a); err != nil {
		t.Fatal(err)
	}
	b := &gobrain.FeedForward{}
	if err := gob.NewDecoder(&buf).Decode(b); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("写した網が元と違う")
	}

	const epochs = 7
	a.Train(patterns, epochs, 0.2, 0.5, false)
	for range epochs {
		b.Train(patterns, 1, 0.2, 0.5, false)
	}
	if !reflect.DeepEqual(a, b) {
		t.Error("1 エポックずつ学習した網が、一度に学習した網と違う")
	}
}

// samplesFromEntriesSequential は並列にする前の作り方（1 局面ずつ順に）
func samplesFromEntriesSequential(ids []string, byID map[string]HistoryEntry) ([]entryResult, []recognize.TrainingSample) {
	results := make([]entryResult, 0, len(ids))
	var fresh []recognize.TrainingSample
	for _, id := range ids {
		e, ok := byID[id]
		if !ok {
			results = append(results, entryResult{ID: id, Error: "履歴にありません"})
			continue
		}
		if !e.IsVerified() {
			results = append(results, entryResult{ID: id, Error: "未確認です（解析タブで内容を確認してください）"})
			continue
		}
		samples, err := samplesFromHistory(e)
		if err != nil {
			results = append(results, entryResult{ID: id, Error: err.Error()})
			continue
		}
		fresh = append(fresh, samples...)
		empty := countEmpty(samples)
		results = append(results, entryResult{ID: id, Pieces: len(samples) - empty, Empty: empty})
	}
	return results, fresh
}

// samplesFromEntriesCheckBoards は突き合わせる局面の数（新しい順）。全件は 0
var samplesFromEntriesCheckBoards = 12

// TestSamplesFromEntriesMatchesSequential は、局面ごとに並列に作った学習サンプルが
// 1 局面ずつ作ったものと中身も並びも同じことを確かめる。
// 履歴に無い ID・未確認の局面が混ざっても、結果の並びは選んだ順のまま
func TestSamplesFromEntriesMatchesSequential(t *testing.T) {
	if testing.Short() {
		t.Skip("-short では外す")
	}
	if !chdirToData(t) {
		t.Skip("data/ が無いのでスキップ")
	}
	h := loadHistory()
	byID := make(map[string]HistoryEntry, len(h.Entries))
	for _, e := range h.Entries {
		byID[e.ID] = e
	}
	var ids []string
	unverified := ""
	for i := len(h.Entries) - 1; i >= 0; i-- {
		e := h.Entries[i]
		if !e.IsVerified() {
			if unverified == "" {
				unverified = e.ID
			}
			continue
		}
		ids = append(ids, e.ID)
		if samplesFromEntriesCheckBoards > 0 && len(ids) >= samplesFromEntriesCheckBoards {
			break
		}
	}
	if len(ids) < 2 {
		t.Skip("確認済みの局面が足りない")
	}
	// 失敗する局面を途中に混ぜる
	ids = append(ids[:1], append([]string{"0000000000000000"}, ids[1:]...)...)
	if unverified != "" {
		ids = append(ids, unverified)
	}

	job := &trainJob{}
	gotRes, got := samplesFromEntries(ids, byID, job)
	wantRes, want := samplesFromEntriesSequential(ids, byID)
	if !reflect.DeepEqual(gotRes, wantRes) {
		t.Errorf("局面ごとの結果が違う\n got %+v\nwant %+v", gotRes, wantRes)
	}
	if len(got) != len(want) {
		t.Fatalf("サンプル数が違う: got %d want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Label != want[i].Label || !reflect.DeepEqual(got[i].Input, want[i].Input) {
			t.Fatalf("%d 件目のサンプルが違う", i)
		}
	}
	if p := job.snapshot(); p.Phase != phaseExtract || p.Done != len(ids) || p.Total != len(ids) {
		t.Errorf("進み具合が合わない: %+v（%d 局面）", p, len(ids))
	}
	t.Logf("%d 局面・%d サンプルで一致を確かめた", len(ids), len(want))
}

// TestTrainProgressEndpoint は進み具合の口の約束を確かめる。
//   - 印の付いた学習の間は工程と件数を返す
//   - 終わったら（または知らない印なら）404
//   - 形の違う印・走っている印は追わない（他の人の学習を上書きしない）
func TestTrainProgressEndpoint(t *testing.T) {
	get := func(id string) (int, trainProgress) {
		rec := httptest.NewRecorder()
		handleTrainProgress(rec, httptest.NewRequest(http.MethodGet, "/api/trainprogress?job="+id, nil))
		var p trainProgress
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, p
	}

	job, end := startTrainJob("abc-123")
	if job == nil {
		t.Fatal("印を登録できない")
	}
	job.setPhase(phaseExtract, 10)
	job.step()
	job.step()
	code, p := get("abc-123")
	if code != http.StatusOK || p.Phase != phaseExtract || p.Done != 2 || p.Total != 10 {
		t.Errorf("進み具合が違う: %d %+v", code, p)
	}

	if dup, _ := startTrainJob("abc-123"); dup != nil {
		t.Error("走っている印を上書きした")
	}
	if bad, _ := startTrainJob("../x"); bad != nil {
		t.Error("形の違う印を受けた")
	}
	if none, _ := startTrainJob(""); none != nil {
		t.Error("印の無い学習を追った")
	}

	end()
	if code, _ := get("abc-123"); code != http.StatusNotFound {
		t.Errorf("終わった学習が %d を返す（404 のはず）", code)
	}

	// 印の無い学習（nil）でも呼べる
	var nilJob *trainJob
	nilJob.setPhase(phaseMerge, 0)
	nilJob.step()
}
