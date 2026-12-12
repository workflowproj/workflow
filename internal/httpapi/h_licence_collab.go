package httpapi

import (
	"context"
	"io"
	"mime"
	"strconv"

	"github.com/workflowproj/workflow/internal/api"
	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/licences"
	"github.com/workflowproj/workflow/internal/tracker"
)

func licenceCommentView(c licences.Comment) api.LicenceComment {
	r := c.Row
	v := api.LicenceComment{Id: r.ID, Body: r.Body, CreatedAt: r.CreatedAt, EditedAt: r.EditedAt, CanEdit: c.CanEdit, CanDelete: c.CanDelete}
	if r.AuthorID != nil {
		v.Author = &api.User{Id: *r.AuthorID, DisplayName: r.AuthorName, Email: r.AuthorEmail, Kind: api.UserKind(r.AuthorKind)}
	}
	return v
}

func (s *Server) ListLicenceHistory(ctx context.Context, req api.ListLicenceHistoryRequestObject) (api.ListLicenceHistoryResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	entries, err := s.Licences.History(ctx, a, req.LicenceId)
	if err != nil {
		return nil, err
	}
	out := api.ListLicenceHistory200JSONResponse{Items: []api.LicenceHistoryEntry{}}
	for _, e := range entries {
		v := api.LicenceHistoryEntry{Id: e.ID, Action: e.Action, ActorType: e.ActorType, CreatedAt: e.At, Detail: e.Detail, Changes: []api.LicenceChange{}}
		if e.ActorID != nil && e.ActorName != "" {
			v.Actor = &api.User{Id: *e.ActorID, DisplayName: e.ActorName, Kind: api.UserKindHuman}
		}
		for _, c := range e.Changes {
			v.Changes = append(v.Changes, api.LicenceChange{Field: c.Field, From: c.From, To: c.To})
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}

func (s *Server) ListLicenceComments(ctx context.Context, req api.ListLicenceCommentsRequestObject) (api.ListLicenceCommentsResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	comments, err := s.Licences.Comments(ctx, a, req.LicenceId)
	if err != nil {
		return nil, err
	}
	out := api.ListLicenceComments200JSONResponse{Items: []api.LicenceComment{}}
	for _, c := range comments {
		out.Items = append(out.Items, licenceCommentView(c))
	}
	return out, nil
}

// ownLicenceComment is a comment its author just wrote or changed.
func ownLicenceComment(ctx context.Context, c dbq.LicenceComment) api.LicenceComment {
	v := api.LicenceComment{Id: c.ID, Body: c.Body, CreatedAt: c.CreatedAt, EditedAt: c.EditedAt, CanEdit: true, CanDelete: true}
	if a, err := actor(ctx); err == nil && a.User != nil {
		uv := tracker.UserView(*a.User)
		v.Author = &uv
	}
	return v
}

func (s *Server) CreateLicenceComment(ctx context.Context, req api.CreateLicenceCommentRequestObject) (api.CreateLicenceCommentResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.Licences.AddComment(ctx, a, req.LicenceId, req.Body.Body)
	if err != nil {
		return nil, err
	}
	return api.CreateLicenceComment201JSONResponse(ownLicenceComment(ctx, c)), nil
}

func (s *Server) UpdateLicenceComment(ctx context.Context, req api.UpdateLicenceCommentRequestObject) (api.UpdateLicenceCommentResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.Licences.EditComment(ctx, a, req.LicenceId, req.CommentId, req.Body.Body)
	if err != nil {
		return nil, err
	}
	return api.UpdateLicenceComment200JSONResponse(ownLicenceComment(ctx, c)), nil
}

func (s *Server) DeleteLicenceComment(ctx context.Context, req api.DeleteLicenceCommentRequestObject) (api.DeleteLicenceCommentResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Licences.DeleteComment(ctx, a, req.LicenceId, req.CommentId); err != nil {
		return nil, err
	}
	return api.DeleteLicenceComment204Response{}, nil
}

func (s *Server) UploadLicenceAttachment(ctx context.Context, req api.UploadLicenceAttachmentRequestObject) (api.UploadLicenceAttachmentResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	// Streamed part by part: the file is never held in memory or in a temporary file.
	for {
		part, err := req.Body.NextPart()
		if err == io.EOF {
			return nil, apperr.Invalid("file", "no file part in the upload")
		}
		if err != nil {
			return nil, apperr.BadRequest("invalid multipart body: %v", err)
		}
		if part.FormName() != "file" {
			continue
		}
		size := int64(-1)
		if v := part.Header.Get("Content-Length"); v != "" {
			size, _ = strconv.ParseInt(v, 10, 64)
		}
		ct := part.Header.Get("Content-Type")
		if mt, _, err := mime.ParseMediaType(ct); err == nil {
			ct = mt
		}
		att, err := s.Licences.Attach(ctx, a, req.LicenceId, part.FileName(), ct, size, part)
		if err != nil {
			return nil, err
		}
		var uploader *api.User
		if a.User != nil {
			uv := tracker.UserView(*a.User)
			uploader = &uv
		}
		return api.UploadLicenceAttachment201JSONResponse{
			Id: att.ID, Filename: att.Filename, ContentType: att.ContentType, Size: att.SizeBytes, CreatedAt: att.CreatedAt, Uploader: uploader,
			Url: "/api/v1/licence-attachments/" + att.ID.String(),
		}, nil
	}
}

func (s *Server) DownloadLicenceAttachment(ctx context.Context, req api.DownloadLicenceAttachmentRequestObject) (api.DownloadLicenceAttachmentResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	att, rc, u, err := s.Licences.OpenAttachment(ctx, a, req.AttachmentId)
	if err != nil {
		return nil, err
	}
	if u != nil {
		return api.DownloadLicenceAttachment302Response{Headers: api.DownloadLicenceAttachment302ResponseHeaders{Location: ptr(u.String())}}, nil
	}
	// Served as a download in a sandbox: an uploaded page or script never runs on this origin.
	if w, _ := httpFrom(ctx); w != nil {
		w.Header().Set("Content-Type", att.ContentType)
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	return api.DownloadLicenceAttachment200ApplicationoctetStreamResponse{
		Body: rc, ContentLength: att.SizeBytes,
		Headers: api.DownloadLicenceAttachment200ResponseHeaders{ContentDisposition: ptr(mime.FormatMediaType("attachment", map[string]string{"filename": att.Filename}))},
	}, nil
}

func (s *Server) DeleteLicenceAttachment(ctx context.Context, req api.DeleteLicenceAttachmentRequestObject) (api.DeleteLicenceAttachmentResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Licences.DeleteAttachment(ctx, a, req.AttachmentId); err != nil {
		return nil, err
	}
	return api.DeleteLicenceAttachment204Response{}, nil
}
