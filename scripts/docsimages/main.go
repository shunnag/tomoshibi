// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Command docsimages copies screenshots of the e2e tour into docs/images/
// for the README and the user guides, scaled down and cropped so that the
// repository stays small:
//
//	go run ./scripts/docsimages -from web/e2e/screenshots/tour -to docs/images NAME...   # "make docs-images"
//
// Each NAME.png is cut to at most -max-height pixels from the top, scaled
// to at most -width pixels wide (area average) and written with the best
// PNG compression. Screenshots are synthetic data from web/e2e/tour.spec.ts.
package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
)

func main() {
	from := flag.String("from", "web/e2e/screenshots/tour", "directory of the tour screenshots")
	to := flag.String("to", "docs/images", "output directory")
	width := flag.Int("width", 960, "largest output width in pixels")
	maxHeight := flag.Int("max-height", 1500, "largest source height in pixels (longer pages are cut at the bottom)")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: docsimages [-from DIR] [-to DIR] NAME...")
		os.Exit(2)
	}
	if err := os.MkdirAll(*to, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, name := range flag.Args() {
		src := filepath.Join(*from, name+".png")
		dst := filepath.Join(*to, name+".png")
		n, err := convert(src, dst, *width, *maxHeight)
		if err != nil {
			fmt.Fprintf(os.Stderr, "docsimages: %s: %v (run make e2e first)\n", src, err)
			os.Exit(1)
		}
		fmt.Printf("%s (%d KiB)\n", dst, n/1024)
	}
}

func convert(src, dst string, width, maxHeight int) (int64, error) {
	f, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	img, err := png.Decode(f)
	_ = f.Close()
	if err != nil {
		return 0, err
	}
	b := img.Bounds()
	if b.Dy() > maxHeight {
		b.Max.Y = b.Min.Y + maxHeight
	}
	out := scale(img, b, width)
	tmp := dst + ".tmp"
	w, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(w, out); err != nil {
		_ = w.Close()
		_ = os.Remove(tmp)
		return 0, err
	}
	if err := w.Close(); err != nil {
		_ = os.Remove(tmp)
		return 0, err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return 0, err
	}
	fi, err := os.Stat(dst)
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// scale copies the part r of src, scaled down by area averaging to at most
// width pixels wide; narrower images are copied as they are.
func scale(src image.Image, r image.Rectangle, width int) *image.NRGBA {
	sw, sh := r.Dx(), r.Dy()
	if width >= sw {
		dst := image.NewNRGBA(image.Rect(0, 0, sw, sh))
		draw.Draw(dst, dst.Bounds(), src, r.Min, draw.Src)
		return dst
	}
	w, h := width, max(1, sh*width/sw)
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	fx, fy := float64(sw)/float64(w), float64(sh)/float64(h)
	for y := range h {
		y0, y1 := float64(y)*fy, float64(y+1)*fy
		for x := range w {
			x0, x1 := float64(x)*fx, float64(x+1)*fx
			var cr, cg, cb, ca, total float64
			for sy := int(y0); float64(sy) < y1 && sy < sh; sy++ {
				wy := min(y1, float64(sy+1)) - max(y0, float64(sy))
				for sx := int(x0); float64(sx) < x1 && sx < sw; sx++ {
					wx := min(x1, float64(sx+1)) - max(x0, float64(sx))
					k := wx * wy
					if k <= 0 {
						continue
					}
					c := color.NRGBAModel.Convert(src.At(r.Min.X+sx, r.Min.Y+sy)).(color.NRGBA)
					cr += float64(c.R) * k
					cg += float64(c.G) * k
					cb += float64(c.B) * k
					ca += float64(c.A) * k
					total += k
				}
			}
			dst.SetNRGBA(x, y, color.NRGBA{R: uint8(cr/total + 0.5), G: uint8(cg/total + 0.5), B: uint8(cb/total + 0.5), A: uint8(ca/total + 0.5)})
		}
	}
	return dst
}
