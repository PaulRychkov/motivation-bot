package logic

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
)

const (
	previewSide    = 320
	previewQuality = 72
)

func Thumbnail(body []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("картинка: %w", err)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, shrink(src, previewSide), &jpeg.Options{Quality: previewQuality}); err != nil {
		return nil, fmt.Errorf("превью: %w", err)
	}
	return out.Bytes(), nil
}

func PhotoPreview(body []byte) (string, error) {
	thumb, err := Thumbnail(body)
	if err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(thumb), nil
}

func shrink(src image.Image, side int) image.Image {
	b := src.Bounds()
	longest := max(b.Dx(), b.Dy())
	if longest <= side {
		return src
	}
	w, h := max(1, b.Dx()*side/longest), max(1, b.Dy()*side/longest)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0, y1 := b.Min.Y+y*b.Dy()/h, b.Min.Y+max(y*b.Dy()/h+1, (y+1)*b.Dy()/h)
		for x := range w {
			x0, x1 := b.Min.X+x*b.Dx()/w, b.Min.X+max(x*b.Dx()/w+1, (x+1)*b.Dx()/w)
			out.SetRGBA(x, y, averageColor(src, x0, y0, x1, y1))
		}
	}
	return out
}

func averageColor(src image.Image, x0, y0, x1, y1 int) color.RGBA {
	var r, g, b, n uint32
	stepX, stepY := max(1, (x1-x0)/4), max(1, (y1-y0)/4)
	for y := y0; y < y1; y += stepY {
		for x := x0; x < x1; x += stepX {
			pr, pg, pb, _ := src.At(x, y).RGBA()
			r, g, b, n = r+pr>>8, g+pg>>8, b+pb>>8, n+1
		}
	}
	return color.RGBA{R: uint8(r / n), G: uint8(g / n), B: uint8(b / n), A: 255}
}
