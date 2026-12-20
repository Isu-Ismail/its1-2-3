package service

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"log"
	"strings"
	"sync"

	"github.com/kbinani/screenshot"
)

var (
	maxEdgeOnce sync.Once
	maxEdge     = DefaultImageMaxEdge
)

// captureMaxEdge returns the configured longest-side limit (read once from the config file).
func captureMaxEdge() int {
	maxEdgeOnce.Do(func() {
		if cfg, err := LoadAppConfig(); err == nil && cfg.ImageMaxEdge > 0 {
			maxEdge = cfg.ImageMaxEdge
		}
	})
	return maxEdge
}

// scaleToFit shrinks src with a box (area-average) filter so its longest side is at most maxEdge.
// Averaging keeps small text readable, unlike nearest-neighbour. Smaller images are returned unchanged.
func scaleToFit(src *image.RGBA, maxEdge int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	long := w
	if h > long {
		long = h
	}
	if long <= maxEdge {
		return src
	}
	ratio := float64(maxEdge) / float64(long)
	nw, nh := int(float64(w)*ratio+0.5), int(float64(h)*ratio+0.5)
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	fx, fy := float64(w)/float64(nw), float64(h)/float64(nh)
	for y := 0; y < nh; y++ {
		sy0, sy1 := int(float64(y)*fy), int(float64(y+1)*fy)
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		if sy1 > h {
			sy1 = h
		}
		for x := 0; x < nw; x++ {
			sx0, sx1 := int(float64(x)*fx), int(float64(x+1)*fx)
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			if sx1 > w {
				sx1 = w
			}
			var r, g, bl, n uint32
			for sy := sy0; sy < sy1; sy++ {
				i := (sy-b.Min.Y)*src.Stride + (sx0-b.Min.X)*4
				for sx := sx0; sx < sx1; sx++ {
					r += uint32(src.Pix[i])
					g += uint32(src.Pix[i+1])
					bl += uint32(src.Pix[i+2])
					n++
					i += 4
				}
			}
			o := y*dst.Stride + x*4
			dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2], dst.Pix[o+3] = uint8(r/n), uint8(g/n), uint8(bl/n), 255
		}
	}
	return dst
}

// CaptureScreenSilent captures the primary screen, scales it so the longest side is at most
// image_max_edge (fewer image tokens) and returns a base64 JPEG data URL.
func CaptureScreenSilent() (string, error) {
	n := screenshot.NumActiveDisplays()
	if n == 0 {
		return "", fmt.Errorf("no active displays available")
	}

	bounds := screenshot.GetDisplayBounds(0)
	img, err := screenshot.CaptureRect(bounds)
	if err != nil {
		return "", fmt.Errorf("failed to capture screen bounds %v: %w", bounds, err)
	}

	scaled := scaleToFit(img, captureMaxEdge())

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: 70}); err != nil {
		return "", fmt.Errorf("failed to encode image to JPEG: %w", err)
	}

	sb := scaled.Bounds()
	log.Printf("[Capture] %dx%d -> %dx%d, %d KB, ~%d image tokens (w*h/750).", bounds.Dx(), bounds.Dy(), sb.Dx(), sb.Dy(), buf.Len()/1024, sb.Dx()*sb.Dy()/750)
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// StitchShots joins several base64 JPEG screenshots top-to-bottom (oldest first) into ONE image,
// so the receiver can solve everything with a single image and the configured prompt.
func StitchShots(b64Images []string) (string, error) {
	if len(b64Images) == 0 {
		return "", fmt.Errorf("no screenshots to stitch")
	}
	if len(b64Images) == 1 {
		return b64Images[0], nil
	}

	imgs := make([]image.Image, 0, len(b64Images))
	width, height := 0, 0
	for i, b64 := range b64Images {
		raw := b64
		if idx := strings.Index(raw, ";base64,"); idx >= 0 {
			raw = raw[idx+len(";base64,"):]
		}
		data, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return "", fmt.Errorf("screenshot %d: bad base64: %w", i+1, err)
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return "", fmt.Errorf("screenshot %d: cannot decode: %w", i+1, err)
		}
		imgs = append(imgs, img)
		if w := img.Bounds().Dx(); w > width {
			width = w
		}
		height += img.Bounds().Dy()
	}

	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	y := 0
	for _, img := range imgs {
		b := img.Bounds()
		draw.Draw(canvas, image.Rect(0, y, b.Dx(), y+b.Dy()), img, b.Min, draw.Src)
		y += b.Dy()
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: 75}); err != nil {
		return "", fmt.Errorf("failed to encode stitched image: %w", err)
	}
	log.Printf("[Capture] Stitched %d screenshots into one %dx%d image (%d KB).", len(imgs), width, height, buf.Len()/1024)
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}
