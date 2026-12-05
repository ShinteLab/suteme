package suteme

import "testing"

const startBoard = "lnsgkgsnl/1r5b1/ppppppppp/9/9/9/PPPPPPPPP/1B5R1/LNSGKGSNL"

func TestCountFromSFENStartpos(t *testing.T) {
	sente, gote := CountFromSFEN(startBoard)
	want := map[string]int{"P": 9, "L": 2, "N": 2, "S": 2, "G": 2, "B": 1, "R": 1, "K": 1}
	for k, v := range want {
		if sente[k] != v {
			t.Errorf("sente[%s] = %d, want %d", k, sente[k], v)
		}
		if gote[k] != v {
			t.Errorf("gote[%s] = %d, want %d", k, gote[k], v)
		}
	}
}
