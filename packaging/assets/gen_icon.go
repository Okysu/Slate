package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

// Generates a crisp 512x512 PNG app icon matching frontend/public/icon.svg for Wails desktop packaging.
func main() {
	const size = 512
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	inRoundedRect := func(x, y, rx, ry, w, h, r float64) bool {
		if x < rx || x > rx+w || y < ry || y > ry+h {
			return false
		}
		cx, cy := x, y
		if x < rx+r {
			cx = rx + r
		} else if x > rx+w-r {
			cx = rx + w - r
		}
		if y < ry+r {
			cy = ry + r
		} else if y > ry+h-r {
			cy = ry + h - r
		}
		dx, dy := x-cx, y-cy
		return dx*dx+dy*dy <= r*r
	}

	inDiamond := func(x, y, cx, cy, rx, ry float64) bool {
		return math.Abs(x-cx)/rx+math.Abs(y-cy)/ry <= 1.0
	}

	distToSeg := func(px, py, x1, y1, x2, y2 float64) float64 {
		dx, dy := x2-x1, y2-y1
		l2 := dx*dx + dy*dy
		if l2 == 0 {
			return math.Hypot(px-x1, py-y1)
		}
		t := math.Max(0, math.Min(1, ((px-x1)*dx+(py-y1)*dy)/l2))
		return math.Hypot(px-(x1+t*dx), py-(y1+t*dy))
	}

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			fx, fy := float64(x), float64(y)
			if !inRoundedRect(fx, fy, 0, 0, size, size, 112) {
				continue
			}
			t := (fx + fy) / (2 * size)
			c := color.NRGBA{
				R: uint8(15 + t*(30-15)),
				G: uint8(23 + t*(41-23)),
				B: uint8(42 + t*(59-42)),
				A: 255,
			}
			// Bottom & middle slate plates
			if inDiamond(fx, fy, 256, 336, 152, 76) {
				c = color.NRGBA{51, 65, 85, 255}
			}
			if inDiamond(fx, fy, 256, 276, 152, 76) {
				c = color.NRGBA{71, 85, 105, 255}
			}
			// Top cyan-blue slate plate
			if inDiamond(fx, fy, 256, 216, 152, 76) {
				c = color.NRGBA{
					R: uint8(56 - t*40),
					G: uint8(189 - t*50),
					B: uint8(248 - t*40),
					A: 255,
				}
			}
			// White git node + push arrow
			if math.Hypot(fx-204, fy-216) <= 18 ||
				distToSeg(fx, fy, 222, 216, 306, 216) <= 10 ||
				distToSeg(fx, fy, 306, 216, 274, 184) <= 10 ||
				distToSeg(fx, fy, 306, 216, 274, 248) <= 10 {
				c = color.NRGBA{248, 250, 252, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}

	outPath := filepath.Join("cmd", "desktop", "build", "appicon.png")
	_ = os.MkdirAll(filepath.Dir(outPath), 0o755)
	f, err := os.Create(outPath)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
}
