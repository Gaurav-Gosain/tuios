package trpclient

import "testing"

func TestPredictionRequiresPlainOverwrite(t *testing.T) {
	for _, tc := range []struct {
		name, start, stop, key string
	}{
		{"insert", "\x1b[4h", "\x1b[4l", "x"},
		{"drawing", "\x1b(0", "\x1b(B", "q"},
		{"shifted drawing", "\x1b)0\x0e", "\x0f", "q"},
		{"UK", "\x1b(A", "\x1b(B", "#"},
		{"single shift G2", "\x1b*0\x1bN", "q\x1b*B", "q"},
		{"single shift G3", "\x1b+0\x1bO", "q\x1b+B", "q"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pr := &predictor{term: newPredictTerm(30, 5), confirmed: true}
			_, _ = pr.term.Write([]byte(tc.start))
			if out := pr.predict([]byte(tc.key), 1, true); len(out) != 0 || len(pr.preds) != 0 {
				t.Fatalf("Prediction changed the pane or queued a key in %s mode: %q", tc.name, out)
			}
			_, _ = pr.term.Write([]byte(tc.stop))
			if !pr.canPredict() {
				t.Fatal("The pane did not resume plain output.")
			}
		})
	}
}
