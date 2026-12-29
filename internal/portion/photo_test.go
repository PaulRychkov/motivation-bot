package portion

import (
	"context"
	"math"
	"strings"
	"testing"
)

func TestPhotoWeightWithARangeBecomesPhotoEvidence(t *testing.T) {
	est := &Estimator{Tables: defaultTables(t)}
	res := est.Estimate(context.Background(), []Line{{Name: "рис", Group: "refined_grains", State: "boiled", Guess: 200, GuessLow: 150, GuessHigh: 300}})
	it := res.Items[0]
	if it.Evidence != EvidencePhoto || it.Grams.Mid != 200 || it.Grams.Low != 150 || it.Grams.High != 300 {
		t.Fatalf("item %+v", it)
	}
	if want := math.Log(2) / (2 * intervalZ); !near(it.Grams.Sigma, want, 1e-6) {
		t.Errorf("sigma %v, want %v", it.Grams.Sigma, want)
	}
	if !strings.Contains(it.Basis, "по фото") {
		t.Errorf("basis %q", it.Basis)
	}
}

func TestPhotoRangeWithOneBoundIsCompleted(t *testing.T) {
	est := &Estimator{Tables: defaultTables(t)}
	res := est.Estimate(context.Background(), []Line{{Name: "рис", Group: "refined_grains", Guess: 200, GuessLow: 100}})
	if it := res.Items[0]; it.Evidence != EvidencePhoto || !near(it.Grams.High, 400, 1e-6) {
		t.Errorf("item %+v", it)
	}
}
