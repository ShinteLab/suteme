package training

import (
	"sort"

	"github.com/ShinteLab/suteme/internal/recognize"
)

// 向きの回転照合だけを担うデータを、学習データから間引いて作る。
//
// **目的は配布**（`recognize.DefaultOrientFile` のコメント）。駒種を NN で読む
// 構成では向きの照合器が無く、分類器に落ちて大きく損をする。照合に要るのは
// 「駒サンプルへの最近傍距離」だけなので、全件は要らない。
//
// **空マス（`ClassEmpty`）は入れない。** `KNN.PieceDistance` が読み飛ばすので
// 持っていても引かれず、ファイルが太るだけ。

// OrientPerClass は向き照合データに残すクラスごとのサンプル数。
//
// **クラスあたりの上限であって、クラスの偏りを直すものではない**
// （少ないクラスを水増ししない。`BalanceData` とは別物）。
//
// 実測（30局面 / 1025 駒マス・手動座標・NN で駒種を読んだときの向きの反転）:
//
//	照合データ無し      69 件   —
//	 20/class (274件)   51 件   0.6MB
//	 60/class (768件)   18 件   1.7MB
//	120/class (1429件)  13 件   3.2MB
//	250/class (2543件)   8 件   5.7MB   ← 現在
//	500/class (4543件)   4 件  10.2MB
//
// **平らにはならないので、大きさで決めるしかない。** 相方の
// `model_v10.json` が 3MB なので、**2 つ合わせて 1 桁 MB に収まる 250** を採る。
// 増やすと推論時間も伸びる（`PieceDistance` は全件走査。185ms → 250ms/局面）。
const OrientPerClass = 250

// BuildOrientData は学習データから向き照合用のサンプルを間引いて返す。
// **空マスは落とす**（`PieceDistance` が読み飛ばすので持っていても引かれない）。
func BuildOrientData(samples []recognize.TrainingSample, perClass int) []recognize.TrainingSample {
	return thinByClass(samples, perClass, false)
}

// thinByClass はクラスごとに perClass 件まで間引く。
//
// **等間隔に抜く（先頭から詰めない）。** 学習データは局面ごとに順に
// 積まれているので、先頭から取ると**古い局面の盤だけ**が残る。
// k-NN の成績は「同じ見た目の盤を見たことがあるか」で決まる
// （_docs/data-collection.md「同じ出所を厚く」・_docs/recognize.md「向きの回転照合」）ので、**見た目の広がりが命**。
// 等間隔なら局面をまたいで散る。
//
// **クラスの偏りは直さない。** 上限をかけるだけで、少ないクラスを
// 水増ししない（`BalanceData` とは別物）。歩 3560 に対し杏 10 のような
// 開きはそのまま残る＝間引いても薄いクラスは薄いまま。
func thinByClass(samples []recognize.TrainingSample, perClass int, keepEmpty bool) []recognize.TrainingSample {
	if perClass <= 0 {
		return nil
	}
	byClass := map[int][]int{}
	for i, s := range samples {
		if s.Label < 0 {
			continue
		}
		if s.Label == recognize.ClassEmpty && !keepEmpty {
			continue
		}
		byClass[s.Label] = append(byClass[s.Label], i)
	}

	classes := make([]int, 0, len(byClass))
	for c := range byClass {
		classes = append(classes, c)
	}
	sort.Ints(classes)

	var out []recognize.TrainingSample
	for _, c := range classes {
		idx := byClass[c]
		if len(idx) <= perClass {
			for _, i := range idx {
				out = append(out, samples[i])
			}
			continue
		}
		// 等間隔に perClass 件。先頭は必ず含める
		for k := 0; k < perClass; k++ {
			out = append(out, samples[idx[k*len(idx)/perClass]])
		}
	}
	return out
}

// rebuildOrientData は学習データから向き照合データを作り直して保存する。
// 作れたサンプル数を返す。**毎回ゼロから作る**（学習データの部分集合なので、
// 累積すると消したはずのサンプルが残る）。
func rebuildOrientData(samples []recognize.TrainingSample) (int, error) {
	out := BuildOrientData(samples, OrientPerClass)
	if len(out) == 0 {
		return 0, nil
	}
	if err := recognize.SaveTrainingData(orientFile, &recognize.TrainingData{Samples: out}); err != nil {
		return 0, err
	}
	logger().Info("Rebuilt orient data",
		"samples", len(out), "perClass", OrientPerClass, "file", orientFile)
	return len(out), nil
}
