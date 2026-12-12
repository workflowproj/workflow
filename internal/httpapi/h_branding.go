package httpapi

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/workflowproj/workflow/internal/api"
	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/branding"
	"github.com/workflowproj/workflow/internal/db"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/tracker"
)

// ---------------------------------------------------------------------------
// Branding: the organisation's name, logo, colour and sign-in message

func brandingView(b dbq.Branding) api.Branding {
	v := api.Branding{ProductName: branding.DefaultName, LoginMessage: b.LoginMessage}
	if b.ProductName != "" {
		v.ProductName = b.ProductName
	}
	if b.AccentColor != "" {
		v.Color = &b.AccentColor
	}
	if b.LogoID != nil {
		v.LogoUrl = ptr(branding.LogoPath(*b.LogoID))
	}
	return v
}

// GetBranding is readable signed out: the sign-in page and the help centre's sign-up page
// wear it.
func (s *Server) GetBranding(ctx context.Context, _ api.GetBrandingRequestObject) (api.GetBrandingResponseObject, error) {
	b, err := s.Q.GetBranding(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetBranding200JSONResponse(brandingView(b)), nil
}

// GetLogo serves a logo to anyone who has its address: emails and signed-out pages show it.
// It is only ever an image this server checked on upload, sent so that a browser treats it
// as nothing else.
func (s *Server) GetLogo(ctx context.Context, req api.GetLogoRequestObject) (api.GetLogoResponseObject, error) {
	l, err := s.Q.GetLogo(ctx, req.LogoId)
	if db.IsNoRows(err) {
		return nil, apperr.NotFound("logo")
	}
	if err != nil {
		return nil, err
	}
	if w, _ := httpFrom(ctx); w != nil {
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		w.Header().Set("Content-Disposition", "inline")
	}
	return api.GetLogo200ImageResponse{
		Body: bytes.NewReader(l.Data), ContentType: l.ContentType, ContentLength: int64(len(l.Data)),
		// The address changes with every upload, so the image never does.
		Headers: api.GetLogo200ResponseHeaders{CacheControl: ptr("public, max-age=31536000, immutable")},
	}, nil
}

func (s *Server) AdminUpdateBranding(ctx context.Context, req api.AdminUpdateBrandingRequestObject) (api.AdminUpdateBrandingResponseObject, error) {
	a, err := orgAdmin(ctx)
	if err != nil {
		return nil, err
	}
	cur, err := s.Q.GetBranding(ctx)
	if err != nil {
		return nil, err
	}
	p := dbq.UpdateBrandingParams{ProductName: cur.ProductName, AccentColor: cur.AccentColor, LoginMessage: cur.LoginMessage}
	changed := map[string]any{}
	if v := req.Body.ProductName; v != nil {
		p.ProductName = strings.Join(strings.Fields(*v), " ")
		if len([]rune(p.ProductName)) > 40 {
			return nil, apperr.Invalid("productName", "the name is at most 40 characters")
		}
		changed["productName"] = p.ProductName
	}
	if v := req.Body.Color; v != nil {
		if p.AccentColor, err = branding.CleanColor("color", *v); err != nil {
			return nil, err
		}
		changed["color"] = p.AccentColor
	}
	if v := req.Body.LoginMessage; v != nil {
		p.LoginMessage = strings.TrimSpace(*v)
		if len([]rune(p.LoginMessage)) > 500 {
			return nil, apperr.Invalid("loginMessage", "the message is at most 500 characters")
		}
		changed["loginMessage"] = p.LoginMessage != ""
	}
	out, err := s.Q.UpdateBranding(ctx, p)
	if err != nil {
		return nil, err
	}
	tracker.Audit(ctx, s.Q, a, "branding.update", "branding", "organisation", nil, changed)
	return api.AdminUpdateBranding200JSONResponse(brandingView(out)), nil
}

func (s *Server) AdminUploadBrandLogo(ctx context.Context, req api.AdminUploadBrandLogoRequestObject) (api.AdminUploadBrandLogoResponseObject, error) {
	a, err := orgAdmin(ctx)
	if err != nil {
		return nil, err
	}
	data, ct, err := logoPart(req.Body)
	if err != nil {
		return nil, err
	}
	out, err := s.setBrandLogo(ctx, data, ct)
	if err != nil {
		return nil, err
	}
	tracker.Audit(ctx, s.Q, a, "branding.logo", "branding", "organisation", nil, map[string]any{"contentType": ct, "bytes": len(data)})
	return api.AdminUploadBrandLogo200JSONResponse(brandingView(out)), nil
}

func (s *Server) AdminDeleteBrandLogo(ctx context.Context, _ api.AdminDeleteBrandLogoRequestObject) (api.AdminDeleteBrandLogoResponseObject, error) {
	a, err := orgAdmin(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.setBrandLogo(ctx, nil, "")
	if err != nil {
		return nil, err
	}
	tracker.Audit(ctx, s.Q, a, "branding.logo", "branding", "organisation", nil, map[string]any{"removed": true})
	return api.AdminDeleteBrandLogo200JSONResponse(brandingView(out)), nil
}

// setBrandLogo replaces the organisation's logo (none with no data) and drops the old image.
func (s *Server) setBrandLogo(ctx context.Context, data []byte, contentType string) (dbq.Branding, error) {
	var out dbq.Branding
	err := db.Tx(ctx, s.Pool, func(_ pgx.Tx, q *dbq.Queries) error {
		cur, err := q.GetBranding(ctx)
		if err != nil {
			return err
		}
		var id *uuid.UUID
		if data != nil {
			created, err := q.CreateLogo(ctx, dbq.CreateLogoParams{Data: data, ContentType: contentType})
			if err != nil {
				return err
			}
			id = &created
		}
		if err := q.SetBrandingLogo(ctx, id); err != nil {
			return err
		}
		if cur.LogoID != nil {
			if err := q.DeleteLogo(ctx, *cur.LogoID); err != nil {
				return err
			}
		}
		out, err = q.GetBranding(ctx)
		return err
	})
	return out, err
}

// logoPart reads the "file" part of a logo upload, part by part (nothing is spilled to disk).
func logoPart(body *multipart.Reader) ([]byte, string, error) {
	for {
		part, err := body.NextPart()
		if err == io.EOF {
			return nil, "", apperr.Invalid("file", "no file part in the upload")
		}
		if err != nil {
			return nil, "", apperr.BadRequest("invalid multipart body: %v", err)
		}
		if part.FormName() != "file" {
			continue
		}
		return branding.ReadLogo(part)
	}
}

// ---------------------------------------------------------------------------
// A project's logo

func (s *Server) UploadProjectLogo(ctx context.Context, req api.UploadProjectLogoRequestObject) (api.UploadProjectLogoResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	// Permission first: an upload from someone who may not change the project is not read.
	if _, _, err := s.Tracker.ProjectFor(ctx, a, req.ProjectKey, authz.ProjectAdmin); err != nil {
		return nil, err
	}
	data, ct, err := logoPart(req.Body)
	if err != nil {
		return nil, err
	}
	v, err := s.projectLogo(ctx, req.ProjectKey, data, ct)
	return api.UploadProjectLogo200JSONResponse(v), err
}

func (s *Server) DeleteProjectLogo(ctx context.Context, req api.DeleteProjectLogoRequestObject) (api.DeleteProjectLogoResponseObject, error) {
	v, err := s.projectLogo(ctx, req.ProjectKey, nil, "")
	return api.DeleteProjectLogo200JSONResponse(v), err
}

func (s *Server) projectLogo(ctx context.Context, key string, data []byte, contentType string) (api.Project, error) {
	a, err := actor(ctx)
	if err != nil {
		return api.Project{}, err
	}
	p, err := s.Tracker.SetProjectLogo(ctx, a, key, data, contentType)
	if err != nil {
		return api.Project{}, err
	}
	_, access, err := s.Tracker.ProjectFor(ctx, a, p.ID.String(), "")
	if err != nil {
		return api.Project{}, err
	}
	return s.Tracker.ProjectView(ctx, p, access)
}
