package licences

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/db"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/notify"
)

// reminderDays are how many days ahead a licence's owner is reminded, the furthest first.
var reminderDays = []int{60, 30, 7}

// NotificationKind is the kind of notification the register sends: renewal reminders and
// comments on a licence, to its owner. People choose how it reaches them like any other kind.
const NotificationKind = "licences"

// reminderStep is the reminder a date this many days away has reached: the nearest threshold
// not yet behind it. Each is sent once, so a licence added 20 days ahead gets the 30-day one.
func reminderStep(daysLeft int) int {
	step := reminderDays[0]
	for _, d := range reminderDays {
		if daysLeft <= d {
			step = d
		}
	}
	return step
}

// Remind tells the owners of licences that renew soon: 60, 30 and 7 days before the renewal
// date, or before the last day to give notice when the licence renews by itself. It runs daily;
// each reminder is recorded, so running it again sends nothing twice.
func (s *Service) Remind(ctx context.Context) error {
	today := s.today()
	rows, err := s.Q.LicencesDueForReminder(ctx, dbq.LicencesDueForReminderParams{Today: today, Until: today.AddDate(0, 0, reminderDays[0])})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := s.remind(ctx, r, today); err != nil {
			s.Log.Warn("licence reminder failed", "licence", r.Licence.ID, "error", err)
		}
	}
	return nil
}

func (s *Service) remind(ctx context.Context, r dbq.LicencesDueForReminderRow, today time.Time) error {
	l := r.Licence
	daysLeft := int(r.DueDate.Sub(today).Hours() / 24)
	u, err := s.Q.GetUser(ctx, *l.OwnerID)
	if err != nil || !u.Active || u.DeletedAt != nil {
		return nil // nobody to tell
	}
	// Someone who can no longer see the project is not told about its licences.
	role, err := s.Tracker.EffectiveOrgRole(ctx, u)
	if err != nil {
		return err
	}
	if _, _, err := s.Tracker.ProjectFor(ctx, authz.UserActor(u, role), l.ProjectID.String(), authz.ProjectBrowse); err != nil {
		return nil
	}

	when := "today"
	switch {
	case daysLeft == 1:
		when = "tomorrow"
	case daysLeft > 1:
		when = fmt.Sprintf("in %d days", daysLeft)
	}
	date := l.RenewalDate.Format("2 January 2006")
	title := fmt.Sprintf("%s renews %s", l.Name, when)
	body := fmt.Sprintf("%s (%s) renews on %s.", l.Name, r.ProjectKey, date)
	if l.AutoRenew {
		title = fmt.Sprintf("%s: last day to give notice is %s", l.Name, when)
		body = fmt.Sprintf("%s (%s) renews by itself on %s. To cancel or change it, tell the vendor by %s.", l.Name, r.ProjectKey, date, r.DueDate.Format("2 January 2006"))
	}
	if c := CostsOf(l, 0); c.Yearly > 0 {
		body += fmt.Sprintf(" It costs %s %.2f a year.", l.Currency, c.Yearly)
	}
	link := "/projects/" + r.ProjectKey + "/licences?licence=" + l.ID.String()

	return db.Tx(ctx, s.Pool, func(tx pgx.Tx, q *dbq.Queries) error {
		n, err := q.MarkLicenceReminder(ctx, dbq.MarkLicenceReminderParams{LicenceID: l.ID, DueDate: r.DueDate, DaysBefore: int32(reminderStep(daysLeft))}) // #nosec G115 -- one of reminderDays
		if err != nil || n == 0 {
			return err // sent already
		}
		return s.Notify.Post(ctx, tx, q, u.ID, notify.Update{
			Kind: NotificationKind, Title: title, Body: body, Link: link, Button: "Open the licence",
			Reason: "You're receiving this because you are the owner of this licence in " + r.ProjectName + ".",
		})
	})
}
