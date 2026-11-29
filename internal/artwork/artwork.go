// Package artwork is a call's picture (SPEC.md R118-R123; issue #195, ADR
// 0061): the images admins upload, the maps the server draws of a
// talkgroup's region, the tile of a group's initials, and the rule that
// says which a call gets.
//
// Every picture is a square PNG or JPEG, so a phone shows it as music
// apps' album art (Android Auto's media card crops to a square) and no
// client needs to read SVG or WebP. Uploads are decoded and drawn again
// here, never stored or served as sent: an SVG is drawn to pixels, so no
// script or link in one ever reaches a browser, and a photo's metadata
// (a camera's location, say) is dropped.
//
// It's pure Go (golang.org/x/image, and oksvg for SVG), as the server must
// stay static and cgo-free (A38). It reads no database: the store and the
// gate give it what it draws.
package artwork

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // decodes WebP uploads
)

// The limits on an upload, and what one becomes.
const (
	// MaxUploadBytes is the largest image an admin may upload.
	MaxUploadBytes = 8 << 20
	// MaxSVGBytes is the largest SVG, which is drawn at once.
	MaxSVGBytes = 1 << 20
	// MaxSourceSide and MaxSourcePixels bound what an upload decodes to,
	// so a small file can't ask for a huge image (256 MB is the API's
	// whole budget, section 7).
	MaxSourceSide   = 8192
	MaxSourcePixels = 4096 * 4096
	// MaxSide is the side of the largest picture kept; MinSide the
	// smallest, to which a tiny upload is enlarged.
	MaxSide = 1024
	MinSide = 64
	// IdealSide is what the admin page asks for (ADR 0061): Android Auto
	// and the phone show the picture at up to about this.
	IdealSide = 512
	// MaxStoredBytes is the most an image kept may take (migration 00031).
	MaxStoredBytes = 2 << 20
)

// The content types of a picture kept.
const (
	PNG  = "image/png"
	JPEG = "image/jpeg"
)

// Errors an upload is refused with.
var (
	// ErrUnsupported is a file that isn't a PNG, JPEG, WebP or SVG.
	ErrUnsupported = errors.New("the file isn't a PNG, JPEG, WebP or SVG image")
	// ErrTooBig is a file, or an image, over the limits.
	ErrTooBig = errors.New("the image is too big")
	// ErrUnreadable is an image that couldn't be decoded.
	ErrUnreadable = errors.New("the image couldn't be read")
)

// Image is an uploaded image as kept: square, a PNG (with transparency) or
// a JPEG (an opaque square photo), at most MaxSide pixels a side.
type Image struct {
	// ID is the SHA-256 of Data, in hex: the same picture is kept once.
	ID          string
	ContentType string
	Size        int
	Data        []byte
	// SourceWidth and SourceHeight are the upload's own, and Format what
	// it was: png, jpeg, webp or svg.
	SourceWidth, SourceHeight int
	Format                    string
}

// Notes are what the admin page says about an upload kept: that it's
// smaller than the ideal, or not square, so padded.
func (im Image) Notes() []string {
	var out []string
	if im.Format != "svg" && max(im.SourceWidth, im.SourceHeight) < IdealSide {
		out = append(out, fmt.Sprintf("It's %d × %d px, smaller than the %d × %d px a car's screen shows, so it may look soft there.",
			im.SourceWidth, im.SourceHeight, IdealSide, IdealSide))
	}
	if im.SourceWidth != im.SourceHeight {
		out = append(out, "It isn't square, so it's centred on a clear square: phones and cars crop pictures to a square.")
	}
	return out
}

// idOf is the SHA-256 of b, in hex.
func idOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// Sniff says what an upload is, by its bytes, never by what it's called:
// png, jpeg, webp, svg, or "".
func Sniff(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		return "jpeg"
	case len(b) >= 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return "webp"
	case looksLikeSVG(b):
		return "svg"
	}
	return ""
}

// Normalize turns an upload into the picture kept: decoded, centred on a
// square of its longer side (at least MinSide, at most MaxSide), and
// encoded again as a PNG, or as a JPEG when it's an opaque square photo.
// Nothing of the file but its pixels is kept.
func Normalize(b []byte) (Image, error) {
	if len(b) > MaxUploadBytes {
		return Image{}, fmt.Errorf("%w: at most %d MB", ErrTooBig, MaxUploadBytes>>20)
	}
	format := Sniff(b)
	var src image.Image
	switch format {
	case "":
		return Image{}, ErrUnsupported
	case "svg":
		if len(b) > MaxSVGBytes {
			return Image{}, fmt.Errorf("%w: an SVG is at most %d MB", ErrTooBig, MaxSVGBytes>>20)
		}
		m, err := drawSVG(b, MaxSide)
		if err != nil {
			return Image{}, err
		}
		src = m
	default:
		cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			return Image{}, ErrUnreadable
		}
		if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxSourceSide || cfg.Height > MaxSourceSide ||
			cfg.Width*cfg.Height > MaxSourcePixels {
			return Image{}, fmt.Errorf("%w: at most %d × %d px", ErrTooBig, 4096, 4096)
		}
		m, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			return Image{}, ErrUnreadable
		}
		src = m
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	im, err := square(src, min(max(w, h, MinSide), MaxSide))
	if err != nil {
		return Image{}, err
	}
	im.SourceWidth, im.SourceHeight, im.Format = w, h, format
	return im, nil
}

// square draws src centred on a clear square of side, then encodes it,
// smaller when it would be over MaxStoredBytes.
func square(src image.Image, side int) (Image, error) {
	for _, s := range []int{side, 768, 512, 256} {
		if s > side {
			continue
		}
		dst := image.NewNRGBA(image.Rect(0, 0, s, s))
		b := src.Bounds()
		w, h := b.Dx(), b.Dy()
		// The longer side fills the square.
		dw, dh := s, s
		if w > h {
			dh = max(1, (h*s+w/2)/w)
		} else if h > w {
			dw = max(1, (w*s+h/2)/h)
		}
		at := image.Rect((s-dw)/2, (s-dh)/2, (s-dw)/2+dw, (s-dh)/2+dh)
		xdraw.CatmullRom.Scale(dst, at, src, b, xdraw.Over, nil)
		data, ct, err := encode(dst, w == h && opaque(dst))
		if err != nil {
			return Image{}, err
		}
		if len(data) <= MaxStoredBytes {
			return Image{ID: idOf(data), ContentType: ct, Size: s, Data: data}, nil
		}
	}
	return Image{}, fmt.Errorf("%w: it doesn't fit in %d MB even at 256 px", ErrTooBig, MaxStoredBytes>>20)
}

func encode(m image.Image, photo bool) ([]byte, string, error) {
	var buf bytes.Buffer
	if photo {
		if err := jpeg.Encode(&buf, m, &jpeg.Options{Quality: 90}); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), JPEG, nil
	}
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, m); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), PNG, nil
}

func opaque(m *image.NRGBA) bool {
	for i := 3; i < len(m.Pix); i += 4 {
		if m.Pix[i] != 0xff {
			return false
		}
	}
	return true
}

// CheckKept checks an image a setup's import brings (ADR 0061): it must be
// what Normalize keeps, a square PNG or JPEG of the size it says, within
// the limits, whose ID is the SHA-256 of its bytes. It's kept as it is, so
// an export imported again exports the same bytes.
func CheckKept(id, contentType string, size int, data []byte) error {
	if len(data) == 0 || len(data) > MaxStoredBytes {
		return fmt.Errorf("%w: an image kept is at most %d MB", ErrTooBig, MaxStoredBytes>>20)
	}
	if idOf(data) != id {
		return errors.New("the image's id isn't the SHA-256 of its data")
	}
	var want string
	switch contentType {
	case PNG:
		want = "png"
	case JPEG:
		want = "jpeg"
	default:
		return errors.New("an image kept is image/png or image/jpeg")
	}
	if Sniff(data) != want {
		return fmt.Errorf("the image's data isn't %s", contentType)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return ErrUnreadable
	}
	if cfg.Width != size || cfg.Height != size || size < MinSide/4 || size > MaxSide {
		return fmt.Errorf("the image is %d × %d px, not a square of the size it says (%d px, at most %d)", cfg.Width, cfg.Height, size, MaxSide)
	}
	return nil
}

// fill paints the whole of m one colour.
func fill(m *image.NRGBA, c color.NRGBA) {
	for i := 0; i < len(m.Pix); i += 4 {
		m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = c.R, c.G, c.B, c.A
	}
}
