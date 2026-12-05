package training

// 学習側の公開 API（`Train` / `SaveModel` など）に出てくる internal の型の窓口。
// training は suteme と同じモジュールなので internal を直接使えるが、使う側
// （このモジュールの外）は internal の型を名指しできないので、ここで別名にして見せる。

import "github.com/ShinteLab/suteme/internal/recognize"

// Model は gobrain の NN による駒種の推論器（`Train` が作り、`SaveModel` が書き出す）。
type Model = recognize.Model
