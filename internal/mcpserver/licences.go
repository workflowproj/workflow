package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/oapi-codegen/nullable"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/workflowproj/workflow/internal/api"
)

// The licence tools call the handlers the app uses. A licence key is never taken or given
// here: none of the inputs has one, and the API never returns one outside its reveal
// operation, which refuses access tokens.

func (t *tools) addLicenceTools(s *mcp.Server, write func(title string, idempotent bool) *mcp.ToolAnnotations) {
	mcp.AddTool(s, &mcp.Tool{Name: "create_licence", Description: "Add a software licence to a project's register (needs the licence.manage permission there). Licence keys cannot be set here: add them in the app.", Annotations: write("Create licence", false)}, t.createLicence)
	mcp.AddTool(s, &mcp.Tool{Name: "update_licence", Description: "Change a licence; only the fields you pass change. Use `clear` to empty seatsPurchased, seatsInUse, owner, startDate, endDate or renewalDate. Licence keys cannot be changed here.", Annotations: write("Update licence", true)}, t.updateLicence)
	mcp.AddTool(s, &mcp.Tool{Name: "assign_licence_seat", Description: "Give someone a seat of a licence for named people: a person with an account (user) or anyone else (name, with an optional email).", Annotations: write("Assign licence seat", false)}, t.assignLicenceSeat)
	mcp.AddTool(s, &mcp.Tool{Name: "remove_licence_seat", Description: "Take a seat of a licence back from its holder (get_licence lists the holders).", Annotations: write("Remove licence seat", true)}, t.removeLicenceSeat)
	mcp.AddTool(s, &mcp.Tool{Name: "comment_on_licence", Description: "Comment on a licence (Markdown). Its owner is notified.", Annotations: write("Comment on licence", false)}, t.commentOnLicence)
}

type licenceRef struct {
	ID string `json:"id" jsonschema:"the licence's id, from list_licences"`
}

func licenceID(ref string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(ref))
	if err != nil {
		return uuid.Nil, fmt.Errorf("%q is not a licence id; list_licences gives each licence's id", ref)
	}
	return id, nil
}

func (t *tools) getLicence(ctx context.Context, _ *mcp.CallToolRequest, in licenceRef) (*mcp.CallToolResult, any, error) {
	ctx, err := t.ctx(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	id, err := licenceID(in.ID)
	if err != nil {
		return nil, nil, err
	}
	l, err := as[api.GetLicence200JSONResponse](t.api.GetLicence(ctx, api.GetLicenceRequestObject{LicenceId: id}))
	if err != nil {
		return nil, nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s — %s", l.ProjectKey, l.Name)
	if l.Vendor != "" {
		b.WriteString(" (" + l.Vendor + ")")
	}
	fmt.Fprintf(&b, "\nId: %s\nStatus: %s\nModel: %s\n", l.Id, l.Status, l.Model)
	if l.SeatsPurchased != nil {
		fmt.Fprintf(&b, "Seats purchased: %d\n", *l.SeatsPurchased)
	}
	if l.SeatsUsed != nil {
		fmt.Fprintf(&b, "Seats used: %d\n", *l.SeatsUsed)
	}
	basis := "for the whole licence"
	if l.CostBasis == api.LicenceCostBasisPerSeat {
		basis = "per seat"
	}
	fmt.Fprintf(&b, "Cost: %s %.2f %s, %s\n", l.Currency, l.Cost, basis, strings.ReplaceAll(string(l.BillingPeriod), "_", "-"))
	if l.YearlyCost > 0 {
		fmt.Fprintf(&b, "A year: %s %.2f (%.2f for unused seats)\n", l.Currency, l.YearlyCost, l.UnusedYearlyCost)
	}
	date := func(label string, d *openapi_types.Date) {
		if d != nil {
			fmt.Fprintf(&b, "%s: %s\n", label, d.Format("2006-01-02"))
		}
	}
	date("Starts", l.StartDate)
	date("Ends", l.EndDate)
	date("Renews", l.RenewalDate)
	if l.AutoRenew {
		fmt.Fprintf(&b, "Renews by itself; %d days of notice\n", l.NoticeDays)
		date("Give notice by", l.NoticeBy)
	}
	if l.Owner != nil {
		fmt.Fprintf(&b, "Owner: %s <%s>\n", l.Owner.DisplayName, l.Owner.Email)
	}
	for label, v := range map[string]string{"Cost centre": l.CostCentre, "Reference": l.Reference, "Contract": l.ContractUrl} {
		if v != "" {
			fmt.Fprintf(&b, "%s: %s\n", label, v)
		}
	}
	if l.HasKey {
		b.WriteString("A licence key is stored; it is only shown in the app.\n")
	}
	if l.Notes != "" {
		b.WriteString("\nNotes:\n" + l.Notes + "\n")
	}
	if l.Seats != nil && len(*l.Seats) > 0 {
		b.WriteString("\nSeat holders:\n")
		for _, s := range *l.Seats {
			fmt.Fprintf(&b, "- %s", s.Name)
			if s.Email != "" {
				b.WriteString(" <" + s.Email + ">")
			}
			if s.Note != "" {
				b.WriteString(" — " + oneLine(s.Note, 120))
			}
			b.WriteString("\n")
		}
	}
	if l.Attachments != nil && len(*l.Attachments) > 0 {
		b.WriteString("\nFiles:\n")
		for _, f := range *l.Attachments {
			fmt.Fprintf(&b, "- %s (%d bytes)\n", f.Filename, f.Size)
		}
	}
	comments, err := as[api.ListLicenceComments200JSONResponse](t.api.ListLicenceComments(ctx, api.ListLicenceCommentsRequestObject{LicenceId: id}))
	if err != nil {
		return nil, nil, err
	}
	if len(comments.Items) > 0 {
		b.WriteString("\nComments:\n")
		for _, c := range comments.Items {
			who := "Someone"
			if c.Author != nil {
				who = c.Author.DisplayName
			}
			fmt.Fprintf(&b, "- %s, %s: %s\n", who, c.CreatedAt.UTC().Format("2006-01-02 15:04"), oneLine(c.Body, 2000))
		}
	}
	return text(b.String()), nil, nil
}

// licenceFields are what create_licence and update_licence take. There is no key among them.
type licenceFields struct {
	Name           string   `json:"name,omitempty" jsonschema:"what is licensed, e.g. the product"`
	Vendor         string   `json:"vendor,omitempty"`
	Status         string   `json:"status,omitempty" jsonschema:"active, trial, cancelled or expired"`
	Model          string   `json:"model,omitempty" jsonschema:"named (seats for named people), floating (a number of people at once) or site (everyone, no seats)"`
	SeatsPurchased *int     `json:"seatsPurchased,omitempty"`
	SeatsInUse     *int     `json:"seatsInUse,omitempty" jsonschema:"floating licences: how many are in use"`
	Cost           *float64 `json:"cost,omitempty" jsonschema:"the price for one billing period, of one seat or of the whole licence (see costBasis)"`
	Currency       string   `json:"currency,omitempty" jsonschema:"three-letter code, e.g. USD, EUR, GBP"`
	CostBasis      string   `json:"costBasis,omitempty" jsonschema:"per_seat or total"`
	BillingPeriod  string   `json:"billingPeriod,omitempty" jsonschema:"monthly, quarterly, annual or one_time"`
	StartDate      string   `json:"startDate,omitempty" jsonschema:"YYYY-MM-DD"`
	EndDate        string   `json:"endDate,omitempty" jsonschema:"YYYY-MM-DD"`
	RenewalDate    string   `json:"renewalDate,omitempty" jsonschema:"YYYY-MM-DD"`
	AutoRenew      *bool    `json:"autoRenew,omitempty" jsonschema:"it renews by itself unless the vendor is told"`
	NoticeDays     *int     `json:"noticeDays,omitempty" jsonschema:"days of notice the vendor needs to cancel"`
	Owner          string   `json:"owner,omitempty" jsonschema:"who is told about renewals: email, name, or me"`
	CostCentre     string   `json:"costCentre,omitempty"`
	Reference      string   `json:"reference,omitempty" jsonschema:"purchase order or contract number"`
	ContractURL    string   `json:"contractUrl,omitempty" jsonschema:"link to the contract"`
	Notes          string   `json:"notes,omitempty" jsonschema:"Markdown"`
}

func strOpt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func licenceDate(field, v string) (*openapi_types.Date, error) {
	if v == "" {
		return nil, nil
	}
	d, err := time.Parse("2006-01-02", v)
	if err != nil {
		return nil, fmt.Errorf("%s must be a date like 2027-03-31", field)
	}
	return &openapi_types.Date{Time: d}, nil
}

type createLicenceIn struct {
	ProjectKey string `json:"projectKey" jsonschema:"the project whose register it goes in"`
	licenceFields
}

func (t *tools) createLicence(ctx context.Context, _ *mcp.CallToolRequest, in createLicenceIn) (*mcp.CallToolResult, any, error) {
	ctx, err := t.ctx(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	body := &api.LicenceInput{
		Name: in.Name, Vendor: strOpt(in.Vendor), Notes: strOpt(in.Notes), SeatsPurchased: in.SeatsPurchased, SeatsInUse: in.SeatsInUse,
		Cost: in.Cost, Currency: strOpt(in.Currency), AutoRenew: in.AutoRenew, NoticeDays: in.NoticeDays, CostCentre: strOpt(in.CostCentre),
		Reference: strOpt(in.Reference), ContractUrl: strOpt(in.ContractURL),
	}
	if in.Status != "" {
		v := api.LicenceStatus(in.Status)
		body.Status = &v
	}
	if in.Model != "" {
		v := api.LicenceModel(in.Model)
		body.Model = &v
	}
	if in.CostBasis != "" {
		v := api.LicenceCostBasis(in.CostBasis)
		body.CostBasis = &v
	}
	if in.BillingPeriod != "" {
		v := api.LicenceBillingPeriod(in.BillingPeriod)
		body.BillingPeriod = &v
	}
	if body.StartDate, err = licenceDate("startDate", in.StartDate); err != nil {
		return nil, nil, err
	}
	if body.EndDate, err = licenceDate("endDate", in.EndDate); err != nil {
		return nil, nil, err
	}
	if body.RenewalDate, err = licenceDate("renewalDate", in.RenewalDate); err != nil {
		return nil, nil, err
	}
	if in.Owner != "" {
		id, err := t.userID(ctx, in.Owner, in.ProjectKey)
		if err != nil {
			return nil, nil, err
		}
		body.OwnerId = &id
	}
	l, err := as[api.CreateLicence201JSONResponse](t.api.CreateLicence(ctx, api.CreateLicenceRequestObject{ProjectKey: in.ProjectKey, Body: body}))
	if err != nil {
		return nil, nil, err
	}
	return text(fmt.Sprintf("Added %s to the licences of %s (id %s).", l.Name, l.ProjectKey, l.Id)), nil, nil
}

type updateLicenceIn struct {
	ID string `json:"id" jsonschema:"the licence's id, from list_licences"`
	licenceFields
	Clear []string `json:"clear,omitempty" jsonschema:"fields to empty: seatsPurchased, seatsInUse, owner, startDate, endDate, renewalDate"`
}

func (t *tools) updateLicence(ctx context.Context, _ *mcp.CallToolRequest, in updateLicenceIn) (*mcp.CallToolResult, any, error) {
	ctx, err := t.ctx(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	id, err := licenceID(in.ID)
	if err != nil {
		return nil, nil, err
	}
	p := &api.LicencePatch{
		Name: strOpt(in.Name), Vendor: strOpt(in.Vendor), Notes: strOpt(in.Notes), Cost: in.Cost, Currency: strOpt(in.Currency),
		AutoRenew: in.AutoRenew, NoticeDays: in.NoticeDays, CostCentre: strOpt(in.CostCentre), Reference: strOpt(in.Reference),
		ContractUrl: strOpt(in.ContractURL),
	}
	if in.Status != "" {
		v := api.LicenceStatus(in.Status)
		p.Status = &v
	}
	if in.Model != "" {
		v := api.LicenceModel(in.Model)
		p.Model = &v
	}
	if in.CostBasis != "" {
		v := api.LicenceCostBasis(in.CostBasis)
		p.CostBasis = &v
	}
	if in.BillingPeriod != "" {
		v := api.LicenceBillingPeriod(in.BillingPeriod)
		p.BillingPeriod = &v
	}
	if in.SeatsPurchased != nil {
		p.SeatsPurchased = nullable.NewNullableWithValue(*in.SeatsPurchased)
	}
	if in.SeatsInUse != nil {
		p.SeatsInUse = nullable.NewNullableWithValue(*in.SeatsInUse)
	}
	for _, f := range []struct {
		name, value string
		set         *nullable.Nullable[openapi_types.Date]
	}{{"startDate", in.StartDate, &p.StartDate}, {"endDate", in.EndDate, &p.EndDate}, {"renewalDate", in.RenewalDate, &p.RenewalDate}} {
		d, err := licenceDate(f.name, f.value)
		if err != nil {
			return nil, nil, err
		}
		if d != nil {
			*f.set = nullable.NewNullableWithValue(*d)
		}
	}
	if in.Owner != "" {
		cur, err := as[api.GetLicence200JSONResponse](t.api.GetLicence(ctx, api.GetLicenceRequestObject{LicenceId: id}))
		if err != nil {
			return nil, nil, err
		}
		owner, err := t.userID(ctx, in.Owner, cur.ProjectKey)
		if err != nil {
			return nil, nil, err
		}
		p.OwnerId = nullable.NewNullableWithValue(owner)
	}
	for _, c := range in.Clear {
		switch c {
		case "seatsPurchased":
			p.SeatsPurchased = nullable.NewNullNullable[int]()
		case "seatsInUse":
			p.SeatsInUse = nullable.NewNullNullable[int]()
		case "owner":
			p.OwnerId = nullable.NewNullNullable[openapi_types.UUID]()
		case "startDate":
			p.StartDate = nullable.NewNullNullable[openapi_types.Date]()
		case "endDate":
			p.EndDate = nullable.NewNullNullable[openapi_types.Date]()
		case "renewalDate":
			p.RenewalDate = nullable.NewNullNullable[openapi_types.Date]()
		default:
			return nil, nil, fmt.Errorf("cannot clear %q; clear takes seatsPurchased, seatsInUse, owner, startDate, endDate or renewalDate", c)
		}
	}
	l, err := as[api.UpdateLicence200JSONResponse](t.api.UpdateLicence(ctx, api.UpdateLicenceRequestObject{LicenceId: id, Body: p}))
	if err != nil {
		return nil, nil, err
	}
	return text(fmt.Sprintf("Updated %s in %s.", l.Name, l.ProjectKey)), nil, nil
}

type assignSeatIn struct {
	ID    string `json:"id" jsonschema:"the licence's id, from list_licences"`
	User  string `json:"user,omitempty" jsonschema:"someone with an account: email, name, or me"`
	Name  string `json:"name,omitempty" jsonschema:"someone without an account"`
	Email string `json:"email,omitempty" jsonschema:"their email address, with name"`
	Note  string `json:"note,omitempty"`
}

func (t *tools) assignLicenceSeat(ctx context.Context, _ *mcp.CallToolRequest, in assignSeatIn) (*mcp.CallToolResult, any, error) {
	ctx, err := t.ctx(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	id, err := licenceID(in.ID)
	if err != nil {
		return nil, nil, err
	}
	body := &api.LicenceSeatInput{Name: strOpt(in.Name), Email: strOpt(in.Email), Note: strOpt(in.Note)}
	if in.User != "" {
		// Anyone with an account can hold a seat, not only people who work in the project.
		u, err := t.userID(ctx, in.User, "")
		if err != nil {
			return nil, nil, err
		}
		body.UserId = &u
	}
	l, err := as[api.AssignLicenceSeat201JSONResponse](t.api.AssignLicenceSeat(ctx, api.AssignLicenceSeatRequestObject{LicenceId: id, Body: body}))
	if err != nil {
		return nil, nil, err
	}
	out := "Seat assigned on " + l.Name + "."
	if l.SeatsUsed != nil && l.SeatsPurchased != nil {
		out += fmt.Sprintf(" %d of %d seats are used.", *l.SeatsUsed, *l.SeatsPurchased)
	}
	return text(out), nil, nil
}

type removeSeatIn struct {
	ID     string `json:"id" jsonschema:"the licence's id, from list_licences"`
	Holder string `json:"holder" jsonschema:"the seat holder's name or email, as get_licence lists them"`
}

func (t *tools) removeLicenceSeat(ctx context.Context, _ *mcp.CallToolRequest, in removeSeatIn) (*mcp.CallToolResult, any, error) {
	ctx, err := t.ctx(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	id, err := licenceID(in.ID)
	if err != nil {
		return nil, nil, err
	}
	l, err := as[api.GetLicence200JSONResponse](t.api.GetLicence(ctx, api.GetLicenceRequestObject{LicenceId: id}))
	if err != nil {
		return nil, nil, err
	}
	ref := strings.TrimSpace(in.Holder)
	var seats []api.LicenceSeat
	if l.Seats != nil {
		seats = *l.Seats
	}
	i := slices.IndexFunc(seats, func(s api.LicenceSeat) bool {
		return ref != "" && (strings.EqualFold(s.Name, ref) || strings.EqualFold(s.Email, ref) || s.Id.String() == ref)
	})
	if i < 0 {
		return nil, nil, fmt.Errorf("nobody matching %q holds a seat of %s; get_licence lists the holders", in.Holder, l.Name)
	}
	if _, err := as[api.RemoveLicenceSeat204Response](t.api.RemoveLicenceSeat(ctx, api.RemoveLicenceSeatRequestObject{LicenceId: id, SeatId: seats[i].Id})); err != nil {
		return nil, nil, err
	}
	return text(fmt.Sprintf("Took the seat of %s back from %s.", l.Name, seats[i].Name)), nil, nil
}

type licenceCommentIn struct {
	ID   string `json:"id" jsonschema:"the licence's id, from list_licences"`
	Body string `json:"body" jsonschema:"Markdown"`
}

func (t *tools) commentOnLicence(ctx context.Context, _ *mcp.CallToolRequest, in licenceCommentIn) (*mcp.CallToolResult, any, error) {
	ctx, err := t.ctx(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	id, err := licenceID(in.ID)
	if err != nil {
		return nil, nil, err
	}
	c, err := as[api.CreateLicenceComment201JSONResponse](t.api.CreateLicenceComment(ctx, api.CreateLicenceCommentRequestObject{LicenceId: id, Body: &api.LicenceCommentInput{Body: in.Body}}))
	if err != nil {
		return nil, nil, err
	}
	return text(fmt.Sprintf("Commented on the licence at %s.", c.CreatedAt.UTC().Format("2006-01-02 15:04"))), nil, nil
}
