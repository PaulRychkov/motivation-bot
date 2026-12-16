package portion

import (
	"math"
	"testing"
)

func near(got, want, tolerance float64) bool { return math.Abs(got-want) <= tolerance }

func TestShapeNamesAreRecognizedWithAliases(t *testing.T) {
	cases := map[string]Shape{
		"heap_cap": ShapeHeapCap, "Heap": ShapeHeapCap, " mound ": ShapeHeapCap, "cutlet": ShapeSlab, "steak": ShapeSlab,
		"disc": ShapeCylinder, "ball": ShapeSphere, "cube": ShapeBox, "triangle": ShapeWedge, "spread": ShapeLayer,
		"soup": ShapeLiquid, "liquid_in_vessel": ShapeLiquid, "chunks": ShapePieces, "hemisphere": ShapeHalfSphere, "egg": ShapeEllipsoid,
		"": ShapeNone, "nonsense": ShapeNone,
	}
	for text, want := range cases {
		if got := ParseShape(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func TestVesselNamesAreRecognized(t *testing.T) {
	cases := map[string]VesselKind{
		"plate": VesselPlate, "Bowl": VesselBowl, "cup": VesselMug, "tumbler": VesselGlass, "lunchbox": VesselBox,
		"skillet": VesselPan, "board": VesselTray, "": VesselNone, "weird": VesselNone,
	}
	for text, want := range cases {
		if got := ParseVessel(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func TestEveryShapeHasASpreadAndADensityKind(t *testing.T) {
	if len(Shapes()) != 11 {
		t.Fatalf("%d shapes", len(Shapes()))
	}
	for _, s := range Shapes() {
		if s.LogSigma() <= 0 || s.LogSigma() >= 1 {
			t.Errorf("%s: spread %v", s, s.LogSigma())
		}
		if s.DensityKind() == "" {
			t.Errorf("%s: no density kind", s)
		}
	}
	if ShapeHeapCap.DensityKind() != KindBulk || ShapeLiquid.DensityKind() != KindLiquid || ShapeSlab.DensityKind() != KindSolid {
		t.Error("density kinds of the basic shapes are wrong")
	}
}

func TestShapeVolumes(t *testing.T) {
	cases := []struct {
		name  string
		shape Shape
		dims  Dims
		fill  float64
		want  float64
	}{
		{"cylinder", ShapeCylinder, Dims{A: 10, H: 2}, 1, math.Pi / 4 * 10 * 10 * 2},
		{"slab with two sides", ShapeSlab, Dims{A: 12, B: 8, H: 2}, 1, math.Pi / 4 * 12 * 8 * 2},
		{"sphere", ShapeSphere, Dims{A: 4}, 1, math.Pi / 6 * 4 * 4 * 4},
		{"ellipsoid", ShapeEllipsoid, Dims{A: 5, B: 4, H: 4}, 1, math.Pi / 6 * 5 * 4 * 4},
		{"half sphere without height", ShapeHalfSphere, Dims{A: 10}, 1, 2.0 / 3.0 * math.Pi * 5 * 5 * 5},
		{"box", ShapeBox, Dims{A: 10, B: 5, H: 2}, 1, 100},
		{"wedge", ShapeWedge, Dims{A: 10, B: 5, H: 2}, 1, 50},
		{"layer", ShapeLayer, Dims{A: 10, B: 10, H: 0.5}, 1, 50},
		{"heap cap", ShapeHeapCap, Dims{A: 12, B: 10, H: 4}, 1, math.Pi * 4 * (3*6*5 + 16) / 6},
		{"heap cap half filled", ShapeHeapCap, Dims{A: 12, B: 10, H: 4}, 0.5, math.Pi * 4 * (3*6*5 + 16) / 6 / 2},
		{"pieces", ShapePieces, Dims{A: 3}, 1, math.Pi / 6 * 27},
		{"fill above one counts as one", ShapeBox, Dims{A: 10, B: 5, H: 2}, 7, 100},
	}
	for _, c := range cases {
		if got := c.shape.Volume(c.dims, c.fill, VesselNone); !near(got, c.want, 1e-6) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestLiquidVolumeFollowsTheVesselWalls(t *testing.T) {
	dims := Dims{A: 14, H: 6}
	bowl := ShapeLiquid.Volume(dims, 1, VesselBowl)
	if want := math.Pi * 6 / 12 * (14*14 + 14*7 + 7*7); !near(bowl, want, 1e-6) {
		t.Errorf("bowl: got %v, want %v", bowl, want)
	}
	straight := ShapeLiquid.Volume(dims, 1, VesselBox)
	if want := math.Pi * 6 / 12 * (3 * 14 * 14); !near(straight, want, 1e-6) || straight <= bowl {
		t.Errorf("box: got %v, want %v", straight, want)
	}
}

func TestVolumeIsZeroWhenTheSizeIsMissing(t *testing.T) {
	for _, s := range []Shape{ShapeCylinder, ShapeSlab, ShapeBox, ShapeWedge, ShapeLayer, ShapeHeapCap, ShapeLiquid} {
		if got := s.Volume(Dims{A: 10, B: 10}, 1, VesselNone); got != 0 {
			t.Errorf("%s without height: %v", s, got)
		}
	}
	if got := ShapeSphere.Volume(Dims{}, 1, VesselNone); got != 0 {
		t.Errorf("no size: %v", got)
	}
	if got := ShapeNone.Volume(Dims{A: 5, B: 5, H: 5}, 1, VesselNone); got != 0 {
		t.Errorf("no shape: %v", got)
	}
}
