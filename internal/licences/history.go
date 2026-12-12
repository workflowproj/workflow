package licences

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/db/dbq"
)

// Change is one field of a licence that changed, as text. A licence key's value is never
// part of it: the key is "set" or "removed". Long text (the notes) is recorded as changed
// without its content.
type Change struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// Changes lists what differs between two states of a licence, in the order of the form.
// ownerName names a person; keyChange is "", "set" or "removed".
func Changes(before, after Input, ownerName func(uuid.UUID) string, keyChange string) []Change {
	var out []Change
	add := func(field, from, to string) {
		if from != to {
			out = append(out, Change{Field: field, From: from, To: to})
		}
	}
	num := func(v *int) string {
		if v == nil {
			return ""
		}
		return strconv.Itoa(*v)
	}
	date := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.Format("2006-01-02")
	}
	owner := func(id *uuid.UUID) string {
		if id == nil {
			return ""
		}
		return ownerName(*id)
	}
	money := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	add("name", before.Name, after.Name)
	add("vendor", before.Vendor, after.Vendor)
	add("status", before.Status, after.Status)
	if (before.OwnerID == nil) != (after.OwnerID == nil) || (before.OwnerID != nil && *before.OwnerID != *after.OwnerID) {
		out = append(out, Change{Field: "owner", From: owner(before.OwnerID), To: owner(after.OwnerID)})
	}
	add("model", before.Model, after.Model)
	add("seatsPurchased", num(before.SeatsPurchased), num(after.SeatsPurchased))
	add("seatsInUse", num(before.SeatsInUse), num(after.SeatsInUse))
	add("cost", money(before.Cost), money(after.Cost))
	add("currency", before.Currency, after.Currency)
	add("costBasis", before.CostBasis, after.CostBasis)
	add("billingPeriod", before.Period, after.Period)
	add("startDate", date(before.StartDate), date(after.StartDate))
	add("endDate", date(before.EndDate), date(after.EndDate))
	add("renewalDate", date(before.RenewalDate), date(after.RenewalDate))
	add("autoRenew", strconv.FormatBool(before.AutoRenew), strconv.FormatBool(after.AutoRenew))
	add("noticeDays", strconv.Itoa(before.NoticeDays), strconv.Itoa(after.NoticeDays))
	add("costCentre", before.CostCentre, after.CostCentre)
	add("reference", before.Reference, after.Reference)
	add("contractUrl", before.ContractURL, after.ContractURL)
	if before.Notes != after.Notes {
		out = append(out, Change{Field: "notes"})
	}
	if keyChange != "" {
		out = append(out, Change{Field: "key", To: keyChange})
	}
	return out
}

// HistoryEntry is one thing that happened to a licence.
type HistoryEntry struct {
	ID        int64
	Action    string // licence.create, licence.update, licence.seat.assign, ...
	ActorID   *uuid.UUID
	ActorName string
	ActorType string
	At        time.Time
	Changes   []Change
	// Detail names what the entry is about: a seat holder or a file.
	Detail string
}

const historyLimit = 500

// History is what happened to a licence, newest first, for anyone who can see it. Who looked
// at its key is shown only to people who manage licences.
func (s *Service) History(ctx context.Context, actor *authz.Actor, id uuid.UUID) ([]HistoryEntry, error) {
	_, _, access, err := s.licence(ctx, actor, id, authz.ProjectBrowse)
	if err != nil {
		return nil, err
	}
	rows, err := s.Q.LicenceHistory(ctx, dbq.LicenceHistoryParams{LicenceID: id.String(), Lim: historyLimit})
	if err != nil {
		return nil, err
	}
	out := make([]HistoryEntry, 0, len(rows))
	for _, r := range rows {
		if r.Action == "licence.key.reveal" && !access.HasWhenActive(authz.LicenceManage) {
			continue
		}
		e := HistoryEntry{ID: r.ID, Action: r.Action, ActorID: r.ActorID, ActorName: r.ActorName, ActorType: r.ActorType, At: r.CreatedAt}
		e.Changes, e.Detail = historyData(r.Action, r.Data)
		out = append(out, e)
	}
	return out, nil
}

// historyData reads an audit entry's data: the changes of an update (also in the shape
// recorded before changes were listed field by field) and what other entries are about.
func historyData(action string, raw []byte) ([]Change, string) {
	var d struct {
		Changes []Change `json:"changes"`
		Holder  string   `json:"holder"`
		File    string   `json:"file"`
		Key     string   `json:"key"`
		Status  *struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"status"`
		Cost *struct {
			From float64 `json:"from"`
			To   float64 `json:"to"`
		} `json:"cost"`
	}
	if json.Unmarshal(raw, &d) != nil {
		return nil, ""
	}
	changes := d.Changes
	if action == "licence.update" && changes == nil {
		if d.Status != nil {
			changes = append(changes, Change{Field: "status", From: d.Status.From, To: d.Status.To})
		}
		if d.Cost != nil {
			changes = append(changes, Change{Field: "cost", From: fmt.Sprintf("%.2f", d.Cost.From), To: fmt.Sprintf("%.2f", d.Cost.To)})
		}
		if d.Key != "" {
			changes = append(changes, Change{Field: "key", To: d.Key})
		}
	}
	detail := d.Holder
	if d.File != "" {
		detail = d.File
	}
	return changes, detail
}
