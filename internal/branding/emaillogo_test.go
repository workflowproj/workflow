package branding

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

// A 240x120 lossless WebP (a teal field with a white block).
const webpLogo = "UklGRjQAAABXRUJQVlA4TCgAAAAv78AdAA/wu/9D/P/tf/7jwUAmgqGB/i01MArwZ4no/wSUxNaY3wNf"

func picture(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	img.Set(0, 0, color.NRGBA{R: 15, G: 118, B: 110, A: 255})
	return img
}

func TestEmailLogo(t *testing.T) {
	var pngBig, pngSmall, pngWide, jpg, gf bytes.Buffer
	_ = png.Encode(&pngBig, picture(600, 300))
	_ = png.Encode(&pngSmall, picture(40, 20))
	_ = png.Encode(&pngWide, picture(4000, 100))
	_ = jpeg.Encode(&jpg, picture(300, 300), nil)
	_ = gif.Encode(&gf, picture(200, 100), nil)
	webp, err := base64.StdEncoding.DecodeString(webpLogo)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		data []byte
		w, h int
	}{
		{"png scaled to the height", pngBig.Bytes(), 112, 56},
		{"small png is not enlarged", pngSmall.Bytes(), 40, 20},
		{"wide png is held to the width", pngWide.Bytes(), 400, 10},
		{"jpeg", jpg.Bytes(), 56, 56},
		{"gif", gf.Bytes(), 112, 56},
		{"webp becomes png", webp, 112, 56},
	}
	for _, c := range cases {
		out := EmailLogo(c.data)
		cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if format != "png" || cfg.Width != c.w || cfg.Height != c.h {
			t.Errorf("%s: %s %dx%d, want png %dx%d", c.name, format, cfg.Width, cfg.Height, c.w, c.h)
		}
		if len(out) > 20<<10 {
			t.Errorf("%s: %d bytes is too much to put in every email", c.name, len(out))
		}
	}
	for name, data := range map[string][]byte{"nothing": nil, "text": []byte("<svg onload=alert(1)>"), "cut short": pngBig.Bytes()[:40]} {
		if out := EmailLogo(data); out != nil {
			t.Errorf("%s gave a rendition of %d bytes", name, len(out))
		}
	}
}
