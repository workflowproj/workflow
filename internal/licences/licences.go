// Package licences is the software licence register: an optional section of a project that
// records what is paid for, who holds the seats, the contract and when it renews. Anyone who
// can browse the project sees its licences and costs; changing them, and seeing licence keys,
// takes the licence.manage permission.
package licences

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/config"
	"github.com/workflowproj/workflow/internal/db"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/jobs"
	"github.com/workflowproj/workflow/internal/notify"
	"github.com/workflowproj/workflow/internal/secure"
	"github.com/workflowproj/workflow/internal/tracker"
)

type Service struct {
	Pool    *pgxpool.Pool
	Q       *dbq.Queries
	Tracker *tracker.Service
	Notify  *notify.Service
	Jobs    jobs.Enqueuer
	Box     *secure.Box
	Cfg     *config.Config
	Log     *slog.Logger
	Now     func() time.Time
}

func New(pool *pgxpool.Pool, tr *tracker.Service, nt *notify.Service, enq jobs.Enqueuer, box *secure.Box, cfg *config.Config, log *slog.Logger) *Service {
	return &Service{Pool: pool, Q: dbq.New(pool), Tracker: tr, Notify: nt, Jobs: enq, Box: box, Cfg: cfg, Log: log, Now: time.Now}
}

// today is the current day (UTC), as dates are stored.
func (s *Service) today() time.Time { return s.Now().UTC().Truncate(24 * time.Hour) }

// Licence is a licence with what is worked out from it. Its key is never part of it.
type Licence struct {
	Row     dbq.Licence
	Project dbq.Project
	Holders int
	Costs   Costs
	// CanManage reports whether the reader may change it and see its key.
	CanManage bool
	// CanComment reports whether the reader may comment on it.
	CanComment bool
}

// maxListed bounds one answer; registers are short lists.
const maxListed = 5000

// Input describes a licence. Key is nil to leave the stored key alone and "" to remove it.
type Input struct {
	Name, Vendor, Notes             string
	OwnerID                         *uuid.UUID
	Status, Model                   string
	SeatsPurchased, SeatsInUse      *int
	Cost                            float64
	Currency, CostBasis, Period     string
	StartDate, EndDate, RenewalDate *time.Time
	AutoRenew                       bool
	NoticeDays                      int
	CostCentre, Reference           string
	ContractURL                     string
	Key                             *string
}

// InputOf is a stored licence as input, the starting point of a change.
func InputOf(l dbq.Licence) Input {
	toInt := func(v *int32) *int {
		if v == nil {
			return nil
		}
		i := int(*v)
		return &i
	}
	return Input{
		Name: l.Name, Vendor: l.Vendor, Notes: l.Notes, OwnerID: l.OwnerID, Status: l.Status, Model: l.Model,
		SeatsPurchased: toInt(l.SeatsPurchased), SeatsInUse: toInt(l.SeatsInUse), Cost: l.CostAmount, Currency: l.Currency,
		CostBasis: l.CostBasis, Period: l.BillingPeriod, StartDate: l.StartDate, EndDate: l.EndDate, RenewalDate: l.RenewalDate,
		AutoRenew: l.AutoRenew, NoticeDays: int(l.NoticeDays), CostCentre: l.CostCentre, Reference: l.Reference, ContractURL: l.ContractUrl,
	}
}

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

const (
	maxSeats = 10_000_000
	maxCost  = 999_999_999_999.99
	maxKey   = 8000
)

func tooLong(s string, n int) bool { return utf8.RuneCountInString(s) > n }

// clean trims and checks an input; holders is how many people hold a seat already.
func (s *Service) clean(ctx context.Context, in *Input, holders int) error {
	in.Name, in.Vendor = strings.TrimSpace(in.Name), strings.TrimSpace(in.Vendor)
	in.CostCentre, in.Reference, in.ContractURL = strings.TrimSpace(in.CostCentre), strings.TrimSpace(in.Reference), strings.TrimSpace(in.ContractURL)
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	switch {
	case in.Name == "":
		return apperr.Invalid("name", "name the licence, e.g. the product")
	case tooLong(in.Name, 200):
		return apperr.Invalid("name", "the name is limited to 200 characters")
	case tooLong(in.Vendor, 200):
		return apperr.Invalid("vendor", "the vendor is limited to 200 characters")
	case tooLong(in.Notes, 20000):
		return apperr.Invalid("notes", "notes are limited to 20,000 characters")
	case tooLong(in.CostCentre, 100):
		return apperr.Invalid("costCentre", "the cost centre is limited to 100 characters")
	case tooLong(in.Reference, 200):
		return apperr.Invalid("reference", "the reference is limited to 200 characters")
	case !slices.Contains(statuses, in.Status):
		return apperr.Invalid("status", "status must be one of %s", strings.Join(statuses, ", "))
	case !slices.Contains(models, in.Model):
		return apperr.Invalid("model", "model must be one of %s", strings.Join(models, ", "))
	case !slices.Contains(bases, in.CostBasis):
		return apperr.Invalid("costBasis", "costBasis must be per_seat or total")
	case !slices.Contains(periods, in.Period):
		return apperr.Invalid("billingPeriod", "billingPeriod must be one of %s", strings.Join(periods, ", "))
	case !currencyCode.MatchString(in.Currency):
		return apperr.Invalid("currency", "currency is a three-letter code such as USD, EUR or GBP")
	case in.Cost < 0 || in.Cost > maxCost:
		return apperr.Invalid("cost", "the cost must be zero or more")
	case in.NoticeDays < 0 || in.NoticeDays > 3650:
		return apperr.Invalid("noticeDays", "the notice period is between 0 and 3650 days")
	}
	in.Cost = round2(in.Cost)
	for field, v := range map[string]*int{"seatsPurchased": in.SeatsPurchased, "seatsInUse": in.SeatsInUse} {
		if v != nil && (*v < 0 || *v > maxSeats) {
			return apperr.Invalid(field, "seats must be zero or more")
		}
	}
	switch in.Model {
	case ModelSite:
		// Everyone is covered: there are no seats to count or to price.
		if in.SeatsPurchased != nil {
			return apperr.Invalid("seatsPurchased", "a site licence has no seats; choose named or floating to count them")
		}
		if in.CostBasis == BasisPerSeat {
			return apperr.Invalid("costBasis", "a site licence has no seats to price; give its total cost")
		}
		if holders > 0 {
			return apperr.Invalid("model", "remove the %d seat holders before making this a site licence", holders)
		}
		in.SeatsInUse = nil
	case ModelNamed:
		in.SeatsInUse = nil // counted from the seat holders
		if in.SeatsPurchased != nil && holders > *in.SeatsPurchased {
			return apperr.Invalid("seatsPurchased", "%d people hold a seat; remove some before lowering the seats below that", holders)
		}
	case ModelFloating:
		if holders > 0 {
			return apperr.Invalid("model", "remove the %d seat holders before making this a floating licence", holders)
		}
		if in.SeatsInUse != nil && in.SeatsPurchased != nil && *in.SeatsInUse > *in.SeatsPurchased {
			return apperr.Invalid("seatsInUse", "seats in use cannot be more than the %d purchased", *in.SeatsPurchased)
		}
	}
	if in.CostBasis == BasisPerSeat && in.SeatsPurchased == nil {
		return apperr.Invalid("seatsPurchased", "say how many seats were purchased to price the licence per seat")
	}
	if in.StartDate != nil && in.EndDate != nil && in.EndDate.Before(*in.StartDate) {
		return apperr.Invalid("endDate", "the contract cannot end before it starts")
	}
	if in.StartDate != nil && in.RenewalDate != nil && in.RenewalDate.Before(*in.StartDate) {
		return apperr.Invalid("renewalDate", "the renewal date cannot be before the start date")
	}
	if in.ContractURL != "" {
		u, err := url.Parse(in.ContractURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || tooLong(in.ContractURL, 2000) {
			return apperr.Invalid("contractUrl", "the contract link must be an http or https address")
		}
	}
	if in.Key != nil && len(*in.Key) > maxKey {
		return apperr.Invalid("key", "the licence key is limited to %d characters", maxKey)
	}
	if in.OwnerID != nil {
		u, err := s.Q.GetUser(ctx, *in.OwnerID)
		if err != nil || !u.Active || u.DeletedAt != nil {
			return apperr.Invalid("ownerId", "the owner must be an active person")
		}
	}
	return nil
}

// keyHint shows that a key is kept without giving it away.
func keyHint(key string) string {
	key = strings.TrimSpace(key)
	if r := []rune(key); len(r) >= 12 {
		return "…" + string(r[len(r)-4:])
	}
	return "stored"
}

func toInt32(v *int) *int32 {
	if v == nil {
		return nil
	}
	i := int32(*v) // #nosec G115 -- bounded by maxSeats in clean
	return &i
}

// section resolves a project whose licence section is on, for someone with a permission in it.
func (s *Service) section(ctx context.Context, actor *authz.Actor, ref string, perm authz.Permission) (dbq.Project, authz.Access, error) {
	p, access, err := s.Tracker.ProjectFor(ctx, actor, ref, perm)
	if err != nil {
		return p, access, err
	}
	if !p.Licences {
		return p, access, apperr.New(404, "licences_off", "licences are not turned on in %s", p.Key)
	}
	return p, access, nil
}

// licence loads a licence for someone with a permission in its project.
func (s *Service) licence(ctx context.Context, actor *authz.Actor, id uuid.UUID, perm authz.Permission) (dbq.Licence, dbq.Project, authz.Access, error) {
	l, err := s.Q.GetLicence(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = apperr.NotFound("licence")
		}
		return l, dbq.Project{}, authz.Access{}, err
	}
	p, access, err := s.section(ctx, actor, l.ProjectID.String(), perm)
	if err != nil {
		// Someone who cannot see the project learns nothing about the licence.
		if ae, ok := apperr.As(err); ok && ae.Status == 404 {
			err = apperr.NotFound("licence")
		}
		return l, p, access, err
	}
	return l, p, access, nil
}

func view(l dbq.Licence, p dbq.Project, holders int, access authz.Access) Licence {
	return Licence{Row: l, Project: p, Holders: holders, Costs: CostsOf(l, holders), CanManage: access.Has(authz.LicenceManage) && !access.Archived(),
		CanComment: access.Has(authz.IssueComment) && !access.Archived()}
}

// List is a project's register.
func (s *Service) List(ctx context.Context, actor *authz.Actor, projectRef string) ([]Licence, Summary, error) {
	p, access, err := s.section(ctx, actor, projectRef, authz.ProjectBrowse)
	if err != nil {
		return nil, Summary{}, err
	}
	rows, err := s.Q.ListLicences(ctx, dbq.ListLicencesParams{ProjectIds: []uuid.UUID{p.ID}, Lim: maxListed})
	if err != nil {
		return nil, Summary{}, err
	}
	out := make([]Licence, 0, len(rows))
	for _, r := range rows {
		out = append(out, view(r.Licence, p, int(r.Holders), access))
	}
	return out, Summarise(out, s.today()), nil
}

// Filter narrows the all-projects list.
type Filter struct {
	Projects []string // keys; empty for every project
	Status   string
	Model    string
	Vendor   string     // exact, case-insensitive
	HolderID *uuid.UUID // licences this person holds a seat of
	// RenewingWithin keeps licences whose renewal date is within this many days (0 for all).
	RenewingWithin int
}

// Overview lists the licences of every project the actor can browse that has the section on.
// Archived projects are not part of it.
func (s *Service) Overview(ctx context.Context, actor *authz.Actor, f Filter) ([]Licence, Summary, []dbq.Project, error) {
	if f.Status != "" && !slices.Contains(statuses, f.Status) {
		return nil, Summary{}, nil, apperr.Invalid("status", "status must be one of %s", strings.Join(statuses, ", "))
	}
	if f.Model != "" && !slices.Contains(models, f.Model) {
		return nil, Summary{}, nil, apperr.Invalid("model", "model must be one of %s", strings.Join(models, ", "))
	}
	all, err := s.Tracker.ListProjects(ctx, actor)
	if err != nil {
		return nil, Summary{}, nil, err
	}
	byID := map[uuid.UUID]tracker.ProjectWithAccess{}
	var ids []uuid.UUID
	projects := []dbq.Project{}
	for _, p := range all {
		if !p.Project.Licences {
			continue
		}
		projects = append(projects, p.Project)
		if len(f.Projects) > 0 && !slices.ContainsFunc(f.Projects, func(k string) bool { return strings.EqualFold(strings.TrimSpace(k), p.Project.Key) }) {
			continue
		}
		byID[p.Project.ID] = p
		ids = append(ids, p.Project.ID)
	}
	out := []Licence{}
	if len(ids) == 0 {
		return out, Summarise(out, s.today()), projects, nil
	}
	rows, err := s.Q.ListLicences(ctx, dbq.ListLicencesParams{ProjectIds: ids, HolderID: f.HolderID, Lim: maxListed})
	if err != nil {
		return nil, Summary{}, nil, err
	}
	today := s.today()
	for _, r := range rows {
		l := r.Licence
		if f.Status != "" && l.Status != f.Status || f.Model != "" && l.Model != f.Model {
			continue
		}
		if f.Vendor != "" && !strings.EqualFold(l.Vendor, strings.TrimSpace(f.Vendor)) {
			continue
		}
		if f.RenewingWithin > 0 && (l.RenewalDate == nil || l.RenewalDate.Before(today) || l.RenewalDate.After(today.AddDate(0, 0, f.RenewingWithin))) {
			continue
		}
		p := byID[l.ProjectID]
		out = append(out, view(l, p.Project, int(r.Holders), p.Access))
	}
	return out, Summarise(out, today), projects, nil
}

// Get is one licence with its seat holders.
func (s *Service) Get(ctx context.Context, actor *authz.Actor, id uuid.UUID) (Licence, []dbq.ListLicenceSeatsRow, error) {
	l, p, access, err := s.licence(ctx, actor, id, authz.ProjectBrowse)
	if err != nil {
		return Licence{}, nil, err
	}
	seats, err := s.Q.ListLicenceSeats(ctx, id)
	if err != nil {
		return Licence{}, nil, err
	}
	return view(l, p, len(seats), access), seats, nil
}

func (s *Service) Create(ctx context.Context, actor *authz.Actor, projectRef string, in Input) (Licence, error) {
	p, access, err := s.section(ctx, actor, projectRef, authz.LicenceManage)
	if err != nil {
		return Licence{}, err
	}
	if err := s.clean(ctx, &in, 0); err != nil {
		return Licence{}, err
	}
	params := dbq.CreateLicenceParams{
		ProjectID: p.ID, Name: in.Name, Vendor: in.Vendor, Notes: in.Notes, OwnerID: in.OwnerID, Status: in.Status, Model: in.Model,
		SeatsPurchased: toInt32(in.SeatsPurchased), SeatsInUse: toInt32(in.SeatsInUse), CostAmount: in.Cost, Currency: in.Currency,
		CostBasis: in.CostBasis, BillingPeriod: in.Period, StartDate: in.StartDate, EndDate: in.EndDate, RenewalDate: in.RenewalDate,
		AutoRenew: in.AutoRenew, NoticeDays: int32(in.NoticeDays), CostCentre: in.CostCentre, Reference: in.Reference, // #nosec G115 -- bounded in clean
		ContractUrl: in.ContractURL, CreatedBy: actor.UserID(),
	}
	if in.Key != nil && strings.TrimSpace(*in.Key) != "" {
		params.KeyEnc, params.KeyHint = s.Box.Seal([]byte(*in.Key)), keyHint(*in.Key)
	}
	l, err := s.Q.CreateLicence(ctx, params)
	if err != nil {
		return Licence{}, err
	}
	tracker.Audit(ctx, s.Q, actor, "licence.create", "licence", l.ID.String(), &p.ID, map[string]any{"name": l.Name, "vendor": l.Vendor})
	return view(l, p, 0, access), nil
}

// Update saves a changed licence; change edits the stored licence as input.
func (s *Service) Update(ctx context.Context, actor *authz.Actor, id uuid.UUID, change func(*Input)) (Licence, error) {
	_, p, access, err := s.licence(ctx, actor, id, authz.LicenceManage)
	if err != nil {
		return Licence{}, err
	}
	var out dbq.Licence
	var holders int32
	err = db.Tx(ctx, s.Pool, func(_ pgx.Tx, q *dbq.Queries) error {
		// Locked, so seats cannot be handed out while the number purchased is lowered.
		cur, err := q.LockLicence(ctx, id)
		if err != nil {
			return apperr.NotFound("licence")
		}
		if holders, err = q.CountLicenceSeats(ctx, id); err != nil {
			return err
		}
		in := InputOf(cur)
		change(&in)
		if err := s.clean(ctx, &in, int(holders)); err != nil {
			return err
		}
		params := dbq.UpdateLicenceParams{
			ID: id, Name: in.Name, Vendor: in.Vendor, Notes: in.Notes, OwnerID: in.OwnerID, Status: in.Status, Model: in.Model,
			SeatsPurchased: toInt32(in.SeatsPurchased), SeatsInUse: toInt32(in.SeatsInUse), CostAmount: in.Cost, Currency: in.Currency,
			CostBasis: in.CostBasis, BillingPeriod: in.Period, StartDate: in.StartDate, EndDate: in.EndDate, RenewalDate: in.RenewalDate,
			AutoRenew: in.AutoRenew, NoticeDays: int32(in.NoticeDays), CostCentre: in.CostCentre, Reference: in.Reference, // #nosec G115 -- bounded in clean
			ContractUrl: in.ContractURL, KeyEnc: cur.KeyEnc, KeyHint: cur.KeyHint,
		}
		keyChanged := false
		if in.Key != nil {
			keyChanged = true
			params.KeyEnc, params.KeyHint = "", ""
			if strings.TrimSpace(*in.Key) != "" {
				params.KeyEnc, params.KeyHint = s.Box.Seal([]byte(*in.Key)), keyHint(*in.Key)
			}
		}
		if out, err = q.UpdateLicence(ctx, params); err != nil {
			return err
		}
		keyChange := ""
		if keyChanged && (cur.KeyEnc != "" || out.KeyEnc != "") {
			keyChange = map[bool]string{true: "set", false: "removed"}[out.KeyEnc != ""]
		}
		changes := Changes(InputOf(cur), InputOf(out), func(u uuid.UUID) string {
			if p, err := q.GetUser(ctx, u); err == nil {
				return p.DisplayName
			}
			return "someone"
		}, keyChange)
		if len(changes) == 0 {
			return nil // saved as it was: nothing for the history
		}
		data := map[string]any{"name": out.Name, "changes": changes}
		tracker.Audit(ctx, q, actor, "licence.update", "licence", id.String(), &p.ID, data)
		return nil
	})
	if err != nil {
		return Licence{}, err
	}
	return view(out, p, int(holders), access), nil
}

func (s *Service) Delete(ctx context.Context, actor *authz.Actor, id uuid.UUID) error {
	l, p, _, err := s.licence(ctx, actor, id, authz.LicenceManage)
	if err != nil {
		return err
	}
	files, err := s.Q.LicenceAttachmentKeys(ctx, id)
	if err != nil {
		return err
	}
	if err := s.Q.DeleteLicence(ctx, id); err != nil {
		return err
	}
	s.forget(ctx, files)
	tracker.Audit(ctx, s.Q, actor, "licence.delete", "licence", id.String(), &p.ID, map[string]any{"name": l.Name, "vendor": l.Vendor})
	return nil
}

// SeatInput names who gets a seat: a person with an account, or someone named by hand.
type SeatInput struct {
	UserID            *uuid.UUID
	Name, Email, Note string
}

// AssignSeat gives someone a seat of a named licence.
func (s *Service) AssignSeat(ctx context.Context, actor *authz.Actor, id uuid.UUID, in SeatInput) (dbq.LicenceSeat, error) {
	_, p, _, err := s.licence(ctx, actor, id, authz.LicenceManage)
	if err != nil {
		return dbq.LicenceSeat{}, err
	}
	in.Name, in.Email, in.Note = strings.TrimSpace(in.Name), strings.TrimSpace(in.Email), strings.TrimSpace(in.Note)
	who := in.Name
	switch {
	case in.UserID != nil:
		u, err := s.Q.GetUser(ctx, *in.UserID)
		if err != nil || u.DeletedAt != nil {
			return dbq.LicenceSeat{}, apperr.Invalid("userId", "no such person")
		}
		in.Name, in.Email, who = "", "", u.DisplayName
	case in.Name == "":
		return dbq.LicenceSeat{}, apperr.Invalid("name", "choose a person, or name who holds the seat")
	case tooLong(in.Name, 200) || tooLong(in.Email, 320):
		return dbq.LicenceSeat{}, apperr.Invalid("name", "the name or email address is too long")
	case in.Email != "" && !strings.Contains(in.Email, "@"):
		return dbq.LicenceSeat{}, apperr.Invalid("email", "that is not an email address")
	}
	if tooLong(in.Note, 500) {
		return dbq.LicenceSeat{}, apperr.Invalid("note", "the note is limited to 500 characters")
	}
	var seat dbq.LicenceSeat
	err = db.Tx(ctx, s.Pool, func(_ pgx.Tx, q *dbq.Queries) error {
		l, err := q.LockLicence(ctx, id)
		if err != nil {
			return apperr.NotFound("licence")
		}
		if l.Model != ModelNamed {
			return apperr.Conflict("not_named", "only licences for named people have seat holders; record the seats in use of a floating licence instead")
		}
		held, err := q.CountLicenceSeats(ctx, id)
		if err != nil {
			return err
		}
		if l.SeatsPurchased != nil && held >= *l.SeatsPurchased {
			return apperr.Conflict("no_seats_left", "all %d seats of %s are taken", *l.SeatsPurchased, l.Name)
		}
		seat, err = q.CreateLicenceSeat(ctx, dbq.CreateLicenceSeatParams{LicenceID: id, UserID: in.UserID, HolderName: in.Name, HolderEmail: in.Email, Note: in.Note, AssignedBy: actor.UserID()})
		if db.IsUniqueViolation(err) {
			return apperr.Conflict("already_holds_seat", "%s already holds a seat of %s", who, l.Name)
		}
		if err != nil {
			return err
		}
		tracker.Audit(ctx, q, actor, "licence.seat.assign", "licence", id.String(), &p.ID, map[string]any{"licence": l.Name, "holder": who})
		return nil
	})
	return seat, err
}

func (s *Service) RemoveSeat(ctx context.Context, actor *authz.Actor, id, seatID uuid.UUID) error {
	l, p, _, err := s.licence(ctx, actor, id, authz.LicenceManage)
	if err != nil {
		return err
	}
	seat, err := s.Q.GetLicenceSeat(ctx, seatID)
	if err != nil || seat.LicenceID != id {
		return apperr.NotFound("seat")
	}
	who := seat.HolderName
	if seat.UserID != nil {
		if u, err := s.Q.GetUser(ctx, *seat.UserID); err == nil {
			who = u.DisplayName
		}
	}
	if err := s.Q.DeleteLicenceSeat(ctx, seatID); err != nil {
		return err
	}
	tracker.Audit(ctx, s.Q, actor, "licence.seat.remove", "licence", id.String(), &p.ID, map[string]any{"licence": l.Name, "holder": who})
	return nil
}

// RevealKey gives the licence key to someone who manages the project's licences, and records
// that they looked. Access tokens are refused: a key is shown to a person in the app.
func (s *Service) RevealKey(ctx context.Context, actor *authz.Actor, id uuid.UUID) (string, error) {
	l, p, _, err := s.licence(ctx, actor, id, authz.ProjectBrowse)
	if err != nil {
		return "", err
	}
	// Reading a key is allowed in an archived project too, so it is checked here rather than
	// as a write.
	access, err := s.Tracker.Authz.Access(ctx, actor, p)
	if err != nil {
		return "", err
	}
	if !access.HasWhenActive(authz.LicenceManage) {
		return "", apperr.Forbidden("you need the %s permission in %s", authz.LicenceManage, p.Key)
	}
	if actor.ViaToken() {
		return "", apperr.Forbidden("licence keys are only shown to people signed in to the app, not to access tokens")
	}
	if l.KeyEnc == "" {
		return "", apperr.New(404, "no_key", "no key is stored for %s", l.Name)
	}
	raw, err := s.Box.Open(l.KeyEnc)
	if err != nil {
		return "", err
	}
	tracker.Audit(ctx, s.Q, actor, "licence.key.reveal", "licence", id.String(), &p.ID, map[string]any{"name": l.Name})
	return string(raw), nil
}
