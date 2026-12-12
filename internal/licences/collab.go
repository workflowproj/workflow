package licences

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/db"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/notify"
	"github.com/workflowproj/workflow/internal/tracker"
)

const (
	maxComment     = 50000
	maxAttachments = 200
)

// Comment is a comment on a licence with what the reader may do with it.
type Comment struct {
	Row dbq.ListLicenceCommentsRow
	// CanEdit: it is theirs and they may still comment. CanDelete: that, or they manage licences.
	CanEdit, CanDelete bool
}

func link(projectKey string, id uuid.UUID) string {
	return "/projects/" + projectKey + "/licences?licence=" + id.String()
}

// Comments are a licence's comments, oldest first, for anyone who can see it.
func (s *Service) Comments(ctx context.Context, actor *authz.Actor, id uuid.UUID) ([]Comment, error) {
	_, _, access, err := s.licence(ctx, actor, id, authz.ProjectBrowse)
	if err != nil {
		return nil, err
	}
	rows, err := s.Q.ListLicenceComments(ctx, id)
	if err != nil {
		return nil, err
	}
	me := actor.UserID()
	writable := !access.Archived()
	out := make([]Comment, 0, len(rows))
	for _, r := range rows {
		own := me != nil && r.AuthorID != nil && *r.AuthorID == *me && writable && access.Has(authz.IssueComment)
		out = append(out, Comment{Row: r, CanEdit: own, CanDelete: own || (writable && access.Has(authz.LicenceManage))})
	}
	return out, nil
}

func cleanComment(body string) (string, error) {
	body = strings.TrimSpace(body)
	switch {
	case body == "":
		return "", apperr.Invalid("body", "write a comment")
	case tooLong(body, maxComment):
		return "", apperr.Invalid("body", "comments are limited to %d characters", maxComment)
	}
	return body, nil
}

// AddComment comments on a licence (anyone who may comment in the project) and tells the
// licence's owner, unless they wrote it.
func (s *Service) AddComment(ctx context.Context, actor *authz.Actor, id uuid.UUID, body string) (dbq.LicenceComment, error) {
	l, p, _, err := s.licence(ctx, actor, id, authz.IssueComment)
	if err != nil {
		return dbq.LicenceComment{}, err
	}
	if body, err = cleanComment(body); err != nil {
		return dbq.LicenceComment{}, err
	}
	var c dbq.LicenceComment
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx, q *dbq.Queries) error {
		if c, err = q.CreateLicenceComment(ctx, dbq.CreateLicenceCommentParams{LicenceID: id, AuthorID: actor.UserID(), Body: body}); err != nil {
			return err
		}
		me := actor.UserID()
		if l.OwnerID == nil || (me != nil && *me == *l.OwnerID) || !s.canSee(ctx, *l.OwnerID, p) {
			return nil
		}
		who := "Someone"
		if actor.User != nil {
			who = actor.User.DisplayName
		}
		return s.Notify.Post(ctx, tx, q, *l.OwnerID, notify.Update{
			Kind: NotificationKind, Title: fmt.Sprintf("%s commented on %s", who, l.Name), Body: body, Link: link(p.Key, id), ActorID: me,
			Button: "Open the licence", Reason: "You're receiving this because you are the owner of this licence in " + p.Name + ".",
		})
	})
	return c, err
}

// canSee reports whether a person is active and can browse a project.
func (s *Service) canSee(ctx context.Context, userID uuid.UUID, p dbq.Project) bool {
	u, err := s.Q.GetUser(ctx, userID)
	if err != nil || !u.Active || u.DeletedAt != nil {
		return false
	}
	role, err := s.Tracker.EffectiveOrgRole(ctx, u)
	if err != nil {
		return false
	}
	_, _, err = s.Tracker.ProjectFor(ctx, authz.UserActor(u, role), p.ID.String(), authz.ProjectBrowse)
	return err == nil
}

// comment loads a comment of a licence for a change by its author, or by someone who manages
// licences when others is true.
func (s *Service) comment(ctx context.Context, actor *authz.Actor, id, commentID uuid.UUID, others bool) (dbq.LicenceComment, error) {
	c, err := s.Q.GetLicenceComment(ctx, commentID)
	if err != nil || c.LicenceID != id {
		// Whether the licence is visible decides what a miss says.
		if _, _, _, lerr := s.licence(ctx, actor, id, authz.ProjectBrowse); lerr != nil {
			return c, lerr
		}
		return c, apperr.NotFound("comment")
	}
	me := actor.UserID()
	if me != nil && c.AuthorID != nil && *c.AuthorID == *me {
		_, _, _, err = s.licence(ctx, actor, id, authz.IssueComment)
		return c, err
	}
	if !others {
		if _, _, _, err := s.licence(ctx, actor, id, authz.ProjectBrowse); err != nil {
			return c, err
		}
		return c, apperr.Forbidden("only its author can edit a comment")
	}
	_, _, _, err = s.licence(ctx, actor, id, authz.LicenceManage)
	return c, err
}

// EditComment changes the author's own comment.
func (s *Service) EditComment(ctx context.Context, actor *authz.Actor, id, commentID uuid.UUID, body string) (dbq.LicenceComment, error) {
	if _, err := s.comment(ctx, actor, id, commentID, false); err != nil {
		return dbq.LicenceComment{}, err
	}
	body, err := cleanComment(body)
	if err != nil {
		return dbq.LicenceComment{}, err
	}
	return s.Q.UpdateLicenceComment(ctx, dbq.UpdateLicenceCommentParams{ID: commentID, Body: body})
}

// DeleteComment removes a comment: its author, or someone who manages the project's licences.
func (s *Service) DeleteComment(ctx context.Context, actor *authz.Actor, id, commentID uuid.UUID) error {
	if _, err := s.comment(ctx, actor, id, commentID, true); err != nil {
		return err
	}
	return s.Q.DeleteLicenceComment(ctx, commentID)
}

// Attachments are the files kept with a licence, oldest first.
func (s *Service) Attachments(ctx context.Context, actor *authz.Actor, id uuid.UUID) ([]dbq.ListLicenceAttachmentsRow, error) {
	if _, _, _, err := s.licence(ctx, actor, id, authz.ProjectBrowse); err != nil {
		return nil, err
	}
	return s.Q.ListLicenceAttachments(ctx, id)
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// Attach keeps a file (a contract, a quote, an invoice) with a licence, in the store and
// within the size limit issue attachments use. It takes licence.manage.
func (s *Service) Attach(ctx context.Context, actor *authz.Actor, id uuid.UUID, filename, contentType string, size int64, r io.Reader) (dbq.LicenceAttachment, error) {
	l, p, _, err := s.licence(ctx, actor, id, authz.LicenceManage)
	if err != nil {
		return dbq.LicenceAttachment{}, err
	}
	limit := s.Cfg.AttachmentMaxBytes
	tooLarge := apperr.TooLarge("attachments are limited to %d MB", limit/1024/1024)
	if size > limit {
		return dbq.LicenceAttachment{}, tooLarge
	}
	if n, err := s.Q.CountLicenceAttachments(ctx, id); err != nil {
		return dbq.LicenceAttachment{}, err
	} else if n >= maxAttachments {
		return dbq.LicenceAttachment{}, apperr.Conflict("too_many_attachments", "a licence keeps up to %d files; remove one first", maxAttachments)
	}
	filename = path.Base(strings.ReplaceAll(filename, "\\", "/"))
	if filename == "." || filename == "/" || filename == "" {
		filename = "attachment"
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	store := s.Tracker.Storage
	key := fmt.Sprintf("licences/%s/%s/%s", p.ID, id, uuid.NewString())
	// Read at most the limit + 1 byte so an understated size cannot bypass the cap.
	counter := &countingReader{r: io.LimitReader(r, limit+1)}
	if err := store.Put(ctx, key, counter, size, contentType); err != nil {
		return dbq.LicenceAttachment{}, fmt.Errorf("store attachment: %w", err)
	}
	if counter.n > limit {
		_ = store.Delete(ctx, key)
		return dbq.LicenceAttachment{}, tooLarge
	}
	var a dbq.LicenceAttachment
	err = db.Tx(ctx, s.Pool, func(_ pgx.Tx, q *dbq.Queries) error {
		var err error
		a, err = q.CreateLicenceAttachment(ctx, dbq.CreateLicenceAttachmentParams{
			LicenceID: id, UploaderID: actor.UserID(), Filename: filename, ContentType: contentType, SizeBytes: counter.n, ObjectKey: key,
		})
		if err != nil {
			return err
		}
		tracker.Audit(ctx, q, actor, "licence.attachment.add", "licence", id.String(), &p.ID, map[string]any{"licence": l.Name, "file": filename})
		return nil
	})
	if err != nil {
		_ = store.Delete(ctx, key)
	}
	return a, err
}

// attachment loads a file of a licence for someone with a permission in its project.
func (s *Service) attachment(ctx context.Context, actor *authz.Actor, id uuid.UUID, perm authz.Permission) (dbq.LicenceAttachment, dbq.Licence, dbq.Project, error) {
	a, err := s.Q.GetLicenceAttachment(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = apperr.NotFound("attachment")
		}
		return a, dbq.Licence{}, dbq.Project{}, err
	}
	l, p, _, err := s.licence(ctx, actor, a.LicenceID, perm)
	if ae, ok := apperr.As(err); ok && ae.Status == 404 {
		err = apperr.NotFound("attachment")
	}
	return a, l, p, err
}

// OpenAttachment gives a licence's file to anyone who can see the licence: its content, or
// the address to fetch it from when the store hands out addresses.
func (s *Service) OpenAttachment(ctx context.Context, actor *authz.Actor, id uuid.UUID) (dbq.LicenceAttachment, io.ReadCloser, *url.URL, error) {
	a, _, _, err := s.attachment(ctx, actor, id, authz.ProjectBrowse)
	if err != nil {
		return a, nil, nil, err
	}
	rc, u, err := s.Tracker.Storage.Open(ctx, a.ObjectKey, a.Filename)
	return a, rc, u, err
}

// DeleteAttachment removes a licence's file (licence.manage).
func (s *Service) DeleteAttachment(ctx context.Context, actor *authz.Actor, id uuid.UUID) error {
	a, l, p, err := s.attachment(ctx, actor, id, authz.LicenceManage)
	if err != nil {
		return err
	}
	if err := s.Q.DeleteLicenceAttachment(ctx, id); err != nil {
		return err
	}
	tracker.Audit(ctx, s.Q, actor, "licence.attachment.remove", "licence", l.ID.String(), &p.ID, map[string]any{"licence": l.Name, "file": a.Filename})
	s.forget(ctx, []string{a.ObjectKey})
	return nil
}

// forget deletes stored files whose records are gone.
func (s *Service) forget(ctx context.Context, keys []string) {
	for _, k := range keys {
		if err := s.Tracker.Storage.Delete(context.WithoutCancel(ctx), k); err != nil {
			s.Log.Warn("licence attachment content not deleted", "key", k, "error", err)
		}
	}
}
