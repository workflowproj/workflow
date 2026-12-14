package branding

import (
	"bytes"
	"context"
	"image"
	_ "image/gif"  // logos may be GIF
	_ "image/jpeg" // or JPEG
	"image/png"
	"sync"

	"github.com/google/uuid"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // or WebP
)

// EmailLogoCID is the Content-ID emails give their logo: <img src="cid:wfm-logo">.
const EmailLogoCID = "wfm-logo"

// Emails show the logo 28 px high; the rendition is twice that for sharp screens.
const (
	emailLogoHeight = 56
	emailLogoWidth  = 400
	// A logo is at most MaxLogoBytes, but a small file can still describe a huge picture.
	emailLogoMaxPixels = 16 << 20
	emailLogoCacheSize = 64
)

// emailLogos keeps renditions by logo id. A logo's id changes whenever it is replaced, so an
// entry never goes stale; nil records a logo no rendition can be made of.
type emailLogos struct {
	mu sync.Mutex
	m  map[uuid.UUID][]byte
}

func (c *emailLogos) get(id uuid.UUID) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.m[id]
	return b, ok
}

func (c *emailLogos) put(id uuid.UUID, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= emailLogoCacheSize {
		c.m = map[uuid.UUID][]byte{}
	}
	c.m[id] = b
}

// emailLogo is the logo as emails carry it: a small PNG sent inside the email, so that it
// shows where the reader's mail service cannot reach this server (a private install) and in
// mail clients that draw no WebP. nil when there is no logo or it cannot be read.
func (r *Resolver) emailLogo(ctx context.Context, id *uuid.UUID) []byte {
	if r == nil || r.Q == nil || id == nil {
		return nil
	}
	if b, ok := r.logos.get(*id); ok {
		return b
	}
	l, err := r.Q.GetLogo(ctx, *id)
	if err != nil {
		return nil // not cached: the database may answer next time
	}
	b := EmailLogo(l.Data)
	r.logos.put(*id, b)
	return b
}

// EmailLogo turns an uploaded logo into the PNG emails carry: at most 56 px high and 400 px
// wide, never enlarged. An animated image gives its first frame. nil if data is no image.
func EmailLogo(data []byte) []byte {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > emailLogoMaxPixels {
		return nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	sb := src.Bounds()
	w, h := sb.Dx(), sb.Dy()
	if h > emailLogoHeight {
		w, h = w*emailLogoHeight/h, emailLogoHeight
	}
	if w > emailLogoWidth {
		w, h = emailLogoWidth, h*emailLogoWidth/w
	}
	w, h = max(w, 1), max(h, 1)
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, sb, draw.Src, nil)
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil
	}
	return out.Bytes()
}
