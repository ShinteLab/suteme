package testutil

import "image"

// StubPredictor は常に同じ駒種を返す推論器（LoadSFEN の配線確認用）
type StubPredictor struct {
	Class int
	Calls int
}

func (s *StubPredictor) Predict(cell image.Image) (int, float64) {
	s.Calls++
	return s.Class, 1.0
}
