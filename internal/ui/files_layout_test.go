package ui

import (
	"math"
	"testing"
)

func TestClampSpan_HonorsMinimums(t *testing.T) {
	t.Parallel()
	if got := clampSpan(1000, 100, 200, 300); got != 200 {
		t.Fatalf("below the minimum = %v, want 200", got)
	}
	if got := clampSpan(1000, 900, 200, 300); got != 700 {
		t.Fatalf("past the other minimum = %v, want 700", got)
	}
	if got := clampSpan(1000, 400, 200, 300); got != 400 {
		t.Fatalf("in range = %v, want 400", got)
	}
	// 100 of room cannot hold 80+80. The ratio of the minimums is half.
	if got := clampSpan(100, 90, 80, 80); got != 50 {
		t.Fatalf("tight room = %v, want 50", got)
	}
}

func TestFilesBeside_PrefersSideBySide(t *testing.T) {
	t.Parallel()
	if !filesBeside(1200, 800, 700, 400) {
		t.Fatal("a wide stage should dock the panel beside the terminal")
	}
	if filesBeside(500, 800, 700, 400) {
		t.Fatal("a narrow stage should dock the panel under the terminal")
	}
	if !filesBeside(300, 200, 700, 400) {
		t.Fatal("when neither axis fits, the longer one is used")
	}
}

func TestSaneShare(t *testing.T) {
	t.Parallel()
	if saneShare(0.4) != 0.4 || saneShare(1) != 1 {
		t.Fatal("a share in (0, 1] should be kept")
	}
	for _, v := range []float32{0, -1, 1.5, float32(math.NaN())} {
		if saneShare(v) != 0 {
			t.Fatalf("saneShare(%v) should be the default", v)
		}
	}
}
