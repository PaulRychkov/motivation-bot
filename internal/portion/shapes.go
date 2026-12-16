package portion

import (
	"math"
	"strings"
)

type Shape string

const (
	ShapeNone       Shape = ""
	ShapeHeapCap    Shape = "heap_cap"
	ShapeSlab       Shape = "slab"
	ShapeCylinder   Shape = "cylinder"
	ShapeSphere     Shape = "sphere"
	ShapeHalfSphere Shape = "half_sphere"
	ShapeEllipsoid  Shape = "ellipsoid"
	ShapeBox        Shape = "box"
	ShapeWedge      Shape = "wedge"
	ShapeLayer      Shape = "layer"
	ShapeLiquid     Shape = "liquid_in_vessel"
	ShapePieces     Shape = "pieces"
)

var allShapes = []Shape{ShapeHeapCap, ShapeSlab, ShapeCylinder, ShapeSphere, ShapeHalfSphere, ShapeEllipsoid, ShapeBox, ShapeWedge, ShapeLayer, ShapeLiquid, ShapePieces}

var shapeAliases = map[string]Shape{
	"heap": ShapeHeapCap, "pile": ShapeHeapCap, "mound": ShapeHeapCap, "dome": ShapeHeapCap, "cap": ShapeHeapCap, "slide": ShapeHeapCap,
	"steak": ShapeSlab, "fillet": ShapeSlab, "patty": ShapeSlab, "cutlet": ShapeSlab, "slice": ShapeSlab, "flat": ShapeSlab, "oval": ShapeSlab,
	"disc": ShapeCylinder, "disk": ShapeCylinder, "roll": ShapeCylinder, "log": ShapeCylinder, "round": ShapeCylinder,
	"ball": ShapeSphere, "cube": ShapeBox, "block": ShapeBox, "rectangle": ShapeBox, "rectangular": ShapeBox,
	"triangle": ShapeWedge, "triangular": ShapeWedge, "spread": ShapeLayer, "film": ShapeLayer, "coating": ShapeLayer, "sheet": ShapeLayer,
	"liquid": ShapeLiquid, "soup": ShapeLiquid, "drink": ShapeLiquid, "liquid_in_bowl": ShapeLiquid, "liquid_in_cup": ShapeLiquid,
	"chunks": ShapePieces, "cubes": ShapePieces, "piece": ShapePieces, "many": ShapePieces, "scattered": ShapePieces, "half": ShapeHalfSphere,
	"hemisphere": ShapeHalfSphere, "semi_sphere": ShapeHalfSphere, "egg": ShapeEllipsoid, "oblong": ShapeEllipsoid,
}

func Shapes() []Shape { return append([]Shape(nil), allShapes...) }

func ParseShape(text string) Shape {
	key := strings.ToLower(strings.TrimSpace(text))
	for _, s := range allShapes {
		if string(s) == key {
			return s
		}
	}
	return shapeAliases[key]
}

var shapeLogSigma = map[Shape]float64{
	ShapeHeapCap: 0.40, ShapePieces: 0.35, ShapeSlab: 0.25, ShapeCylinder: 0.22, ShapeSphere: 0.20, ShapeHalfSphere: 0.30,
	ShapeEllipsoid: 0.25, ShapeBox: 0.20, ShapeWedge: 0.30, ShapeLayer: 0.45, ShapeLiquid: 0.18,
}

func (s Shape) LogSigma() float64 { return shapeLogSigma[s] }

func (s Shape) OneMass() bool { return s == ShapeHeapCap || s == ShapeLayer }

type DensityKind string

const (
	KindBulk   DensityKind = "bulk"
	KindSolid  DensityKind = "solid"
	KindLiquid DensityKind = "liquid"
)

func (s Shape) DensityKind() DensityKind {
	switch s {
	case ShapeHeapCap, ShapePieces, ShapeLayer:
		return KindBulk
	case ShapeLiquid:
		return KindLiquid
	}
	return KindSolid
}

type VesselKind string

const (
	VesselPlate VesselKind = "plate"
	VesselBowl  VesselKind = "bowl"
	VesselMug   VesselKind = "mug"
	VesselGlass VesselKind = "glass"
	VesselTray  VesselKind = "tray"
	VesselPan   VesselKind = "pan"
	VesselBox   VesselKind = "box"
	VesselNone  VesselKind = "none"
)

var vesselBottomRatio = map[VesselKind]float64{
	VesselPlate: 0.55, VesselBowl: 0.5, VesselMug: 0.85, VesselGlass: 0.8, VesselTray: 0.9, VesselPan: 0.9, VesselBox: 1, VesselNone: 1,
}

var vesselAliases = map[string]VesselKind{
	"dish": VesselPlate, "saucer": VesselPlate, "soup_plate": VesselBowl, "deep_plate": VesselBowl, "cup": VesselMug, "tumbler": VesselGlass,
	"container": VesselBox, "lunchbox": VesselBox, "skillet": VesselPan, "pot": VesselPan, "board": VesselTray, "": VesselNone,
}

func ParseVessel(text string) VesselKind {
	key := strings.ToLower(strings.TrimSpace(text))
	if _, ok := vesselBottomRatio[VesselKind(key)]; ok {
		return VesselKind(key)
	}
	if v, ok := vesselAliases[key]; ok {
		return v
	}
	return VesselNone
}

func (v VesselKind) BottomRatio() float64 {
	if r, ok := vesselBottomRatio[v]; ok {
		return r
	}
	return 1
}

func ellipseArea(a, b float64) float64 { return math.Pi / 4 * a * b }

func frustumVolume(topDiameter, bottomDiameter, depth float64) float64 {
	return math.Pi * depth / 12 * (topDiameter*topDiameter + topDiameter*bottomDiameter + bottomDiameter*bottomDiameter)
}

func (s Shape) Volume(d Dims, fill float64, vessel VesselKind) float64 {
	a, b, h := float64(d.A), float64(d.B), float64(d.H)
	if a <= 0 {
		return 0
	}
	if b <= 0 {
		b = a
	}
	if fill <= 0 || fill > 1 {
		fill = 1
	}
	var v float64
	switch s {
	case ShapeHeapCap:
		if h <= 0 {
			return 0
		}
		v = math.Pi * h * (3*(a/2)*(b/2) + h*h) / 6
	case ShapeSlab, ShapeCylinder:
		if h <= 0 {
			return 0
		}
		v = ellipseArea(a, b) * h
	case ShapeSphere, ShapeEllipsoid:
		if h <= 0 {
			h = min(a, b)
		}
		v = math.Pi / 6 * a * b * h
	case ShapeHalfSphere:
		if h <= 0 {
			h = min(a, b) / 2
		}
		v = 2.0 / 3.0 * math.Pi * (a / 2) * (b / 2) * h
	case ShapeBox, ShapeLayer:
		if h <= 0 {
			return 0
		}
		v = a * b * h
	case ShapeWedge:
		if h <= 0 {
			return 0
		}
		v = a * b * h / 2
	case ShapeLiquid:
		if h <= 0 {
			return 0
		}
		v = frustumVolume(a, a*vessel.BottomRatio(), h)
	case ShapePieces:
		if h <= 0 {
			h = min(a, b)
		}
		v = math.Pi / 6 * a * b * h
	default:
		return 0
	}
	return v * fill
}
