package branding

import (
	"bytes"
	"testing"
)

func TestAccentIsReadable(t *testing.T) {
	for _, c := range []string{"#2563eb", "#ffdd00", "#000000", "#ffffff", "#ff69b4", "#0f766e", "#7f7f7f"} {
		l, d := OnLight(c), OnDark(c)
		if got := contrast(parse(l), parse(lightSurface)); got < minContrast {
			t.Errorf("%s on light → %s, contrast %.2f", c, l, got)
		}
		if got := contrast(parse(d), parse(darkSurface)); got < minContrast {
			t.Errorf("%s on dark → %s, contrast %.2f", c, d, got)
		}
	}
	if got := OnLight("#1d4ed8"); got != "#1d4ed8" {
		t.Errorf("a readable colour is kept as chosen, got %s", got)
	}
}

func TestCleanColor(t *testing.T) {
	if c, err := CleanColor("c", " #AbCdEf "); err != nil || c != "#abcdef" {
		t.Errorf("got %q, %v", c, err)
	}
	if c, err := CleanColor("c", ""); err != nil || c != "" {
		t.Errorf("empty: got %q, %v", c, err)
	}
	for _, bad := range []string{"red", "#fff", "#12345g", "url(x)", "#2563eb;}"} {
		if _, err := CleanColor("c", bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestReadLogo(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	if _, ct, err := ReadLogo(bytes.NewReader(png)); err != nil || ct != "image/png" {
		t.Errorf("png: %q, %v", ct, err)
	}
	for name, data := range map[string][]byte{
		"svg":   []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"html":  []byte("<html><body>hi</body></html>"),
		"empty": nil,
		"large": append(append([]byte{}, png...), make([]byte, MaxLogoBytes)...),
	} {
		if _, _, err := ReadLogo(bytes.NewReader(data)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
