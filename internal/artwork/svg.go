package artwork

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"regexp"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// SVG uploads are drawn to pixels on upload and kept as a PNG (ADR 0061):
// an SVG is a document that can carry scripts, links and styles that
// fetch, and a phone's media session can't show one. oksvg draws paths,
// shapes, fills, strokes and gradients; it ignores what it doesn't know
// (text, filters, embedded images, CSS), and it never fetches anything.
// The admin page shows the picture as drawn, so what's missing is seen.

var svgStart = regexp.MustCompile(`(?s)^\s*(<\?xml[^>]*\?>\s*)?(<!--.*?-->\s*|<!DOCTYPE[^>]*>\s*)*<svg[\s>]`)

func looksLikeSVG(b []byte) bool {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if len(b) > 4096 {
		b = b[:4096]
	}
	return svgStart.Match(b)
}

// drawSVG draws an SVG with its longer side at side pixels, on clear.
func drawSVG(b []byte, side int) (m image.Image, err error) {
	defer func() {
		// oksvg is a third party's parser of the admin's file: a panic in
		// it is an unreadable image, never the API's.
		if r := recover(); r != nil {
			m, err = nil, ErrUnreadable
		}
	}()
	icon, err := oksvg.ReadIconStream(bytes.NewReader(b), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrUnreadable, "the SVG couldn't be read")
	}
	vw, vh := icon.ViewBox.W, icon.ViewBox.H
	if !(vw > 0 && vh > 0) || math.IsInf(vw, 0) || math.IsInf(vh, 0) {
		return nil, fmt.Errorf("%w: the SVG has no size (a viewBox, or width and height)", ErrUnreadable)
	}
	w, h := side, side
	if vw > vh {
		h = max(1, int(math.Round(float64(side)*vh/vw)))
	} else if vh > vw {
		w = max(1, int(math.Round(float64(side)*vw/vh)))
	}
	icon.SetTarget(0, 0, float64(w), float64(h))
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	scanner := rasterx.NewScannerGV(w, h, rgba, rgba.Bounds())
	icon.Draw(rasterx.NewDasher(w, h, scanner), 1)
	return rgba, nil
}
