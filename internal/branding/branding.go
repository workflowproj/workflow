// Package branding holds an organisation's own look: its product name, logo, colour and
// sign-in message, and the logo and colour of each project. The UI reads it from the API;
// emails ask this package.
package branding

import (
	"context"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/db/dbq"
)

// DefaultName is the product's name where the organisation has not chosen its own.
const DefaultName = "Workflow"

// MaxLogoBytes bounds a logo: it is stored in the database and sent with every email header.
const MaxLogoBytes = 512 << 10

var colorPattern = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// logoTypes are the image formats a logo may be: the ones every browser and mail client draws.
// (No SVG: mail clients don't show it, and it can carry script.)
var logoTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// Brand is the look of the application, or of one project within it.
type Brand struct {
	// Name is the product name, never empty.
	Name string
	// Color is the chosen colour as #rrggbb, or "" for the default.
	Color string
	// LogoURL is the logo's absolute address, or "".
	LogoURL string
	// EmailLogo is the logo as a small PNG for emails to carry inline, or nil.
	EmailLogo []byte
	// LoginMessage is shown on the sign-in page.
	LoginMessage string
}

// Accent is the brand colour as emails use it on a light and on a dark background ("" and ""
// without a colour: the default look).
func (b Brand) Accent() (light, dark string) {
	if b.Color == "" {
		return "", ""
	}
	return OnLight(b.Color), OnDark(b.Color)
}

// Resolver reads branding for the parts of the server that write emails.
type Resolver struct {
	Q         *dbq.Queries
	PublicURL string

	logos emailLogos
}

// LogoPath is the API path a logo is served at.
func LogoPath(id uuid.UUID) string { return "/api/v1/logos/" + id.String() }

func (r *Resolver) logoURL(id *uuid.UUID) string {
	if r == nil || id == nil {
		return ""
	}
	return strings.TrimRight(r.PublicURL, "/") + LogoPath(*id)
}

// App is the organisation's branding. It never fails: without a database answer the default
// look is used, so that an email is still sent.
func (r *Resolver) App(ctx context.Context) Brand {
	b := Brand{Name: DefaultName}
	if r == nil || r.Q == nil {
		return b
	}
	row, err := r.Q.GetBranding(ctx)
	if err != nil {
		return b
	}
	if row.ProductName != "" {
		b.Name = row.ProductName
	}
	b.Color, b.LoginMessage, b.LogoURL = row.AccentColor, row.LoginMessage, r.logoURL(row.LogoID)
	b.EmailLogo = r.emailLogo(ctx, row.LogoID)
	return b
}

// Project is a project's branding: its own logo and colour where it has them, the
// organisation's otherwise.
func (r *Resolver) Project(ctx context.Context, p dbq.Project) Brand {
	b := r.App(ctx)
	if p.Color != "" {
		b.Color = p.Color
	}
	if p.LogoID != nil {
		b.LogoURL = r.logoURL(p.LogoID)
		b.EmailLogo = r.emailLogo(ctx, p.LogoID)
	}
	return b
}

// CleanColor validates a colour (#rrggbb, any case) and returns it in lower case; "" stays "".
func CleanColor(field, v string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return "", nil
	}
	if !colorPattern.MatchString(v) {
		return "", apperr.Invalid(field, "a colour is written #rrggbb, like #2563eb")
	}
	return v, nil
}

// ReadLogo reads an uploaded logo: at most MaxLogoBytes, and really one of the image formats
// (by its content, not by what the upload claims).
func ReadLogo(r io.Reader) ([]byte, string, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxLogoBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 {
		return nil, "", apperr.Invalid("file", "the file is empty")
	}
	if len(data) > MaxLogoBytes {
		return nil, "", apperr.TooLarge("a logo is at most %d KB", MaxLogoBytes>>10)
	}
	ct := http.DetectContentType(data)
	if !logoTypes[ct] {
		return nil, "", apperr.Invalid("file", "a logo is a PNG, JPEG, GIF or WebP image")
	}
	return data, ct, nil
}
