package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/workflowproj/workflow/internal/api"
	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/csvexport"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/identity"
	"github.com/workflowproj/workflow/internal/licences"
	"github.com/workflowproj/workflow/internal/tracker"
)

func apiDate(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	return &openapi_types.Date{Time: *t}
}

func intPtr32(v *int32) *int {
	if v == nil {
		return nil
	}
	i := int(*v)
	return &i
}

// licenceView is a licence as the API gives it; owners are looked up once per answer.
func (s *Server) licenceView(ctx context.Context, l licences.Licence, users map[uuid.UUID]*api.User) api.Licence {
	r := l.Row
	v := api.Licence{
		Id: r.ID, ProjectId: r.ProjectID, ProjectKey: l.Project.Key, ProjectName: l.Project.Name, Name: r.Name, Vendor: r.Vendor, Notes: r.Notes,
		Status: api.LicenceStatus(r.Status), Model: api.LicenceModel(r.Model), SeatsPurchased: intPtr32(r.SeatsPurchased), SeatsInUse: intPtr32(r.SeatsInUse),
		SeatsUsed: l.Costs.SeatsUsed, UnusedSeats: l.Costs.UnusedSeats, Cost: r.CostAmount, Currency: r.Currency,
		CostBasis: api.LicenceCostBasis(r.CostBasis), BillingPeriod: api.LicenceBillingPeriod(r.BillingPeriod),
		YearlyCost: l.Costs.Yearly, MonthlyCost: l.Costs.Monthly, OneTimeCost: l.Costs.OneTime, UnusedYearlyCost: l.Costs.UnusedYearly,
		StartDate: apiDate(r.StartDate), EndDate: apiDate(r.EndDate), RenewalDate: apiDate(r.RenewalDate), AutoRenew: r.AutoRenew,
		NoticeDays: int(r.NoticeDays), NoticeBy: apiDate(l.Costs.NoticeBy), CostCentre: r.CostCentre, Reference: r.Reference, ContractUrl: r.ContractUrl,
		HasKey: r.KeyEnc != "", KeyHint: r.KeyHint, CanManage: l.CanManage, CanComment: l.CanComment, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.OwnerID != nil {
		if _, ok := users[*r.OwnerID]; !ok {
			users[*r.OwnerID] = nil
			if u, err := s.Q.GetUser(ctx, *r.OwnerID); err == nil {
				uv := tracker.UserView(u)
				users[*r.OwnerID] = &uv
			}
		}
		v.Owner = users[*r.OwnerID]
	}
	return v
}

func licenceSummary(sum licences.Summary) api.LicenceSummary {
	out := api.LicenceSummary{
		Licences: sum.Licences, Live: sum.Live, SeatsPurchased: sum.SeatsPurchased, SeatsUsed: sum.SeatsUsed, UnusedSeats: sum.UnusedSeats,
		RenewingSoon: sum.RenewingSoon, Totals: []api.LicenceTotal{},
	}
	for _, t := range sum.Totals {
		out.Totals = append(out.Totals, api.LicenceTotal{Currency: t.Currency, Licences: t.Licences, YearlyCost: t.Yearly, MonthlyCost: t.Monthly, OneTimeCost: t.OneTime, UnusedYearlyCost: t.UnusedYearly})
	}
	return out
}

// licenceDetail is a licence with its seat holders.
func (s *Server) licenceDetail(ctx context.Context, id uuid.UUID) (api.Licence, error) {
	a, err := actor(ctx)
	if err != nil {
		return api.Licence{}, err
	}
	l, seats, err := s.Licences.Get(ctx, a, id)
	if err != nil {
		return api.Licence{}, err
	}
	v := s.licenceView(ctx, l, map[uuid.UUID]*api.User{})
	out := []api.LicenceSeat{}
	for _, seat := range seats {
		sv := api.LicenceSeat{Id: seat.ID, Name: seat.HolderName, Email: seat.HolderEmail, Note: seat.Note, AssignedAt: seat.AssignedAt}
		if seat.UserID != nil {
			sv.Name, sv.Email = seat.UserName, seat.UserEmail
			sv.User = &api.User{Id: *seat.UserID, DisplayName: sv.Name, Email: sv.Email, Kind: api.UserKindHuman}
		}
		out = append(out, sv)
	}
	v.Seats = &out
	files, err := s.Licences.Attachments(ctx, a, id)
	if err != nil {
		return api.Licence{}, err
	}
	atts := []api.LicenceAttachment{}
	for _, f := range files {
		var uploader *api.User
		if f.UploaderID != nil && f.UploaderName != "" {
			uploader = &api.User{Id: *f.UploaderID, DisplayName: f.UploaderName, Email: f.UploaderEmail, Kind: api.UserKindHuman}
		}
		atts = append(atts, api.LicenceAttachment{
			Id: f.ID, Filename: f.Filename, ContentType: f.ContentType, Size: f.SizeBytes, CreatedAt: f.CreatedAt, Uploader: uploader,
			Url: "/api/v1/licence-attachments/" + f.ID.String(),
		})
	}
	v.Attachments = &atts
	n, err := s.Q.CountLicenceComments(ctx, id)
	if err != nil {
		return api.Licence{}, err
	}
	count := int(n)
	v.CommentCount = &count
	return v, nil
}

func (s *Server) ListProjectLicences(ctx context.Context, req api.ListProjectLicencesRequestObject) (api.ListProjectLicencesResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	items, sum, err := s.Licences.List(ctx, a, req.ProjectKey)
	if err != nil {
		return nil, err
	}
	out := api.ListProjectLicences200JSONResponse{Items: []api.Licence{}, Summary: licenceSummary(sum)}
	users := map[uuid.UUID]*api.User{}
	for _, l := range items {
		out.Items = append(out.Items, s.licenceView(ctx, l, users))
	}
	return out, nil
}

func (s *Server) ListLicences(ctx context.Context, req api.ListLicencesRequestObject) (api.ListLicencesResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	p := req.Params
	f := licences.Filter{Status: string(deref(p.Status)), Model: string(deref(p.Model)), Vendor: deref(p.Vendor), HolderID: p.HolderId, RenewingWithin: deref(p.RenewingWithin)}
	if p.Projects != nil && strings.TrimSpace(*p.Projects) != "" {
		f.Projects = strings.Split(*p.Projects, ",")
	}
	items, sum, projects, err := s.Licences.Overview(ctx, a, f)
	if err != nil {
		return nil, err
	}
	out := api.ListLicences200JSONResponse{Items: []api.Licence{}, Summary: licenceSummary(sum)}
	users := map[uuid.UUID]*api.User{}
	for _, l := range items {
		out.Items = append(out.Items, s.licenceView(ctx, l, users))
	}
	for _, pr := range projects {
		out.Projects = append(out.Projects, struct {
			Key  string `json:"key"`
			Name string `json:"name"`
		}{pr.Key, pr.Name})
	}
	return out, nil
}

func (s *Server) GetLicence(ctx context.Context, req api.GetLicenceRequestObject) (api.GetLicenceResponseObject, error) {
	v, err := s.licenceDetail(ctx, req.LicenceId)
	if err != nil {
		return nil, err
	}
	return api.GetLicence200JSONResponse(v), nil
}

func datePtr(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	return &d.Time
}

func (s *Server) CreateLicence(ctx context.Context, req api.CreateLicenceRequestObject) (api.CreateLicenceResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	in := licences.Input{
		Name: b.Name, Vendor: deref(b.Vendor), Notes: deref(b.Notes), OwnerID: b.OwnerId,
		Status: licences.StatusActive, Model: licences.ModelNamed, SeatsPurchased: b.SeatsPurchased, SeatsInUse: b.SeatsInUse,
		Cost: deref(b.Cost), Currency: "USD", CostBasis: licences.BasisTotal, Period: licences.PeriodAnnual,
		StartDate: datePtr(b.StartDate), EndDate: datePtr(b.EndDate), RenewalDate: datePtr(b.RenewalDate), AutoRenew: deref(b.AutoRenew),
		NoticeDays: deref(b.NoticeDays), CostCentre: deref(b.CostCentre), Reference: deref(b.Reference), ContractURL: deref(b.ContractUrl), Key: b.Key,
	}
	if b.Status != nil {
		in.Status = string(*b.Status)
	}
	if b.Model != nil {
		in.Model = string(*b.Model)
	}
	if b.Currency != nil && strings.TrimSpace(*b.Currency) != "" {
		in.Currency = *b.Currency
	}
	if b.CostBasis != nil {
		in.CostBasis = string(*b.CostBasis)
	}
	if b.BillingPeriod != nil {
		in.Period = string(*b.BillingPeriod)
	}
	l, err := s.Licences.Create(ctx, a, req.ProjectKey, in)
	if err != nil {
		return nil, err
	}
	return api.CreateLicence201JSONResponse(s.licenceView(ctx, l, map[uuid.UUID]*api.User{})), nil
}

func (s *Server) UpdateLicence(ctx context.Context, req api.UpdateLicenceRequestObject) (api.UpdateLicenceResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	set := func(dst *string, src *string) {
		if src != nil {
			*dst = *src
		}
	}
	_, err = s.Licences.Update(ctx, a, req.LicenceId, func(in *licences.Input) {
		set(&in.Name, b.Name)
		set(&in.Vendor, b.Vendor)
		set(&in.Notes, b.Notes)
		set(&in.Currency, b.Currency)
		set(&in.CostCentre, b.CostCentre)
		set(&in.Reference, b.Reference)
		set(&in.ContractURL, b.ContractUrl)
		if b.Status != nil {
			in.Status = string(*b.Status)
		}
		if b.Model != nil {
			in.Model = string(*b.Model)
		}
		if b.CostBasis != nil {
			in.CostBasis = string(*b.CostBasis)
		}
		if b.BillingPeriod != nil {
			in.Period = string(*b.BillingPeriod)
		}
		if b.Cost != nil {
			in.Cost = *b.Cost
		}
		if b.AutoRenew != nil {
			in.AutoRenew = *b.AutoRenew
		}
		if b.NoticeDays != nil {
			in.NoticeDays = *b.NoticeDays
		}
		if o := opt(b.OwnerId); o.Set {
			in.OwnerID = o.Value
		}
		if o := opt(b.SeatsPurchased); o.Set {
			in.SeatsPurchased = o.Value
		}
		if o := opt(b.SeatsInUse); o.Set {
			in.SeatsInUse = o.Value
		}
		if o := dateOpt(b.StartDate, b.StartDate.MustGet); o.Set {
			in.StartDate = o.Value
		}
		if o := dateOpt(b.EndDate, b.EndDate.MustGet); o.Set {
			in.EndDate = o.Value
		}
		if o := dateOpt(b.RenewalDate, b.RenewalDate.MustGet); o.Set {
			in.RenewalDate = o.Value
		}
		in.Key = b.Key
	})
	if err != nil {
		return nil, err
	}
	v, err := s.licenceDetail(ctx, req.LicenceId)
	if err != nil {
		return nil, err
	}
	return api.UpdateLicence200JSONResponse(v), nil
}

func (s *Server) DeleteLicence(ctx context.Context, req api.DeleteLicenceRequestObject) (api.DeleteLicenceResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Licences.Delete(ctx, a, req.LicenceId); err != nil {
		return nil, err
	}
	return api.DeleteLicence204Response{}, nil
}

func (s *Server) AssignLicenceSeat(ctx context.Context, req api.AssignLicenceSeatRequestObject) (api.AssignLicenceSeatResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	if _, err := s.Licences.AssignSeat(ctx, a, req.LicenceId, licences.SeatInput{UserID: b.UserId, Name: deref(b.Name), Email: deref(b.Email), Note: deref(b.Note)}); err != nil {
		return nil, err
	}
	v, err := s.licenceDetail(ctx, req.LicenceId)
	if err != nil {
		return nil, err
	}
	return api.AssignLicenceSeat201JSONResponse(v), nil
}

func (s *Server) RemoveLicenceSeat(ctx context.Context, req api.RemoveLicenceSeatRequestObject) (api.RemoveLicenceSeatResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Licences.RemoveSeat(ctx, a, req.LicenceId, req.SeatId); err != nil {
		return nil, err
	}
	return api.RemoveLicenceSeat204Response{}, nil
}

func (s *Server) RevealLicenceKey(ctx context.Context, req api.RevealLicenceKeyRequestObject) (api.RevealLicenceKeyResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	key, err := s.Licences.RevealKey(ctx, a, req.LicenceId)
	if err != nil {
		return nil, err
	}
	return api.RevealLicenceKey200JSONResponse{Key: key}, nil
}

var licenceCSVHeader = []string{
	"Project", "Name", "Vendor", "Status", "Model", "Seats purchased", "Seats used", "Unused seats", "Cost", "Currency", "Cost basis",
	"Billing period", "Yearly cost", "Monthly cost", "One-time cost", "Unused yearly cost", "Start date", "End date", "Renewal date",
	"Auto-renew", "Notice days", "Notice by", "Owner", "Cost centre", "Reference", "Contract", "Notes",
}

// exportLicences writes the all-projects licence list as CSV (GET /api/v1/licences/export).
// Licence keys are never part of it.
func (s *Server) exportLicences(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a := identity.ActorFrom(ctx)
	if a == nil {
		WriteProblem(s.Log, w, r, apperr.Unauthorized())
		return
	}
	q := r.URL.Query()
	f := licences.Filter{Status: q.Get("status"), Model: q.Get("model"), Vendor: q.Get("vendor")}
	if v := strings.TrimSpace(q.Get("projects")); v != "" {
		f.Projects = strings.Split(v, ",")
	}
	if v := q.Get("holderId"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			WriteProblem(s.Log, w, r, apperr.Invalid("holderId", "holderId is not an id"))
			return
		}
		f.HolderID = &id
	}
	if v := q.Get("renewingWithin"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			WriteProblem(s.Log, w, r, apperr.Invalid("renewingWithin", "renewingWithin is a number of days"))
			return
		}
		f.RenewingWithin = n
	}
	items, _, _, err := s.Licences.Overview(ctx, a, f)
	if err != nil {
		WriteProblem(s.Log, w, r, err)
		return
	}
	owners := map[uuid.UUID]string{}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="licences-%s.csv"`, s.Tracker.Now().UTC().Format("2006-01-02-1504")))
	w.Header().Set("Cache-Control", "no-store")
	out := csvexport.NewWriter(w)
	if err := out.Write(licenceCSVHeader); err != nil {
		return
	}
	num := func(v *int) string {
		if v == nil {
			return ""
		}
		return strconv.Itoa(*v)
	}
	money := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	for _, l := range items {
		row := l.Row
		owner := ""
		if row.OwnerID != nil {
			name, ok := owners[*row.OwnerID]
			if !ok {
				var u dbq.User
				if u, err = s.Q.GetUser(ctx, *row.OwnerID); err == nil {
					name = u.DisplayName
				}
				owners[*row.OwnerID] = name
			}
			owner = name
		}
		if err := out.Write([]string{
			l.Project.Key, csvexport.Cell(row.Name), csvexport.Cell(row.Vendor), row.Status, row.Model, num(intPtr32(row.SeatsPurchased)), num(l.Costs.SeatsUsed),
			num(l.Costs.UnusedSeats), money(row.CostAmount), row.Currency, row.CostBasis, row.BillingPeriod, money(l.Costs.Yearly), money(l.Costs.Monthly),
			money(l.Costs.OneTime), money(l.Costs.UnusedYearly), csvexport.Date(row.StartDate), csvexport.Date(row.EndDate), csvexport.Date(row.RenewalDate),
			strconv.FormatBool(row.AutoRenew), strconv.Itoa(int(row.NoticeDays)), csvexport.Date(l.Costs.NoticeBy), csvexport.Cell(owner),
			csvexport.Cell(row.CostCentre), csvexport.Cell(row.Reference), csvexport.Cell(row.ContractUrl), csvexport.Cell(row.Notes),
		}); err != nil {
			return
		}
	}
	if err := out.Flush(); err != nil {
		s.Log.Debug("export not delivered", "error", err)
	}
}
