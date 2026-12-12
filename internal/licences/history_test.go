package licences

import (
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestChanges(t *testing.T) {
	ana, ben := uuid.New(), uuid.New()
	names := map[uuid.UUID]string{ana: "Ana", ben: "Ben"}
	name := func(id uuid.UUID) string { return names[id] }
	five, six := 5, 6
	day := time.Date(2031, 3, 1, 0, 0, 0, 0, time.UTC)
	before := Input{Name: "Editor", Status: StatusActive, Model: ModelNamed, SeatsPurchased: &five, Cost: 10, Currency: "EUR", CostBasis: BasisPerSeat, Period: PeriodMonthly, OwnerID: &ana, Notes: "old"}

	if got := Changes(before, before, name, ""); len(got) != 0 {
		t.Fatalf("nothing changed: %v", got)
	}
	after := before
	after.Status, after.SeatsPurchased, after.Cost, after.OwnerID, after.RenewalDate, after.AutoRenew, after.Notes = StatusTrial, &six, 12.5, &ben, &day, true, "new and secret"
	want := []Change{
		{"status", "active", "trial"}, {"owner", "Ana", "Ben"}, {"seatsPurchased", "5", "6"}, {"cost", "10.00", "12.50"},
		{"renewalDate", "", "2031-03-01"}, {"autoRenew", "false", "true"}, {"notes", "", ""}, {"key", "", "set"},
	}
	if got := Changes(before, after, name, "set"); !reflect.DeepEqual(got, want) {
		t.Fatalf("changes:\n got %v\nwant %v", got, want)
	}
	// Clearing the owner and the seats.
	after = before
	after.OwnerID, after.SeatsPurchased = nil, nil
	want = []Change{{"owner", "Ana", ""}, {"seatsPurchased", "5", ""}, {"key", "", "removed"}}
	if got := Changes(before, after, name, "removed"); !reflect.DeepEqual(got, want) {
		t.Fatalf("cleared:\n got %v\nwant %v", got, want)
	}
}

func TestHistoryData(t *testing.T) {
	changes, detail := historyData("licence.update", []byte(`{"name":"x","changes":[{"field":"status","from":"active","to":"trial"}]}`))
	if len(changes) != 1 || changes[0].To != "trial" || detail != "" {
		t.Fatalf("new shape: %v %q", changes, detail)
	}
	// The shape recorded before changes were listed field by field.
	changes, _ = historyData("licence.update", []byte(`{"name":"x","cost":{"from":10,"to":12,"currency":"EUR"},"status":{"from":"active","to":"trial"},"key":"set"}`))
	if len(changes) != 3 || changes[1] != (Change{"cost", "10.00", "12.00"}) || changes[2] != (Change{"key", "", "set"}) {
		t.Fatalf("old shape: %v", changes)
	}
	if _, detail := historyData("licence.seat.assign", []byte(`{"licence":"x","holder":"Sam"}`)); detail != "Sam" {
		t.Fatalf("holder: %q", detail)
	}
	if _, detail := historyData("licence.attachment.add", []byte(`{"licence":"x","file":"contract.pdf"}`)); detail != "contract.pdf" {
		t.Fatalf("file: %q", detail)
	}
}
