package domain

import (
	"cmp"
	"slices"
	"time"

	"zenvosoft.com/dairy-collection-management-app/internal/platform/store"
)

// Ways to group the milk report.
const (
	ByDay    = "day"
	ByFarmer = "farmer"
	ByCentre = "centre"
	ByMilk   = "milk"
)

// GroupRow is one line of the milk report.
type GroupRow struct {
	ID   int64 // of the farmer, 0 for other groups
	Name string
	Sum
}

// Report sums the milk of days in [from, to).
func (s *Service) Report(by string, centreID int64, from, to time.Time) ([]GroupRow, Sum, error) {
	var out []GroupRow
	var total Sum
	err := s.db.View(func(tx *store.Tx) error {
		shifts, farmers, centres := index(tx, s.shifts), index(tx, s.farmers), index(tx, s.centres)
		rows, keys := map[string]*GroupRow{}, []string{}
		for _, d := range s.deliveries.List(tx, func(d Delivery) bool { return d.Status != Void }) {
			x := shifts[d.ShiftID]
			if (centreID != 0 && x.CentreID != centreID) || !within(x.Date, from, to) {
				continue
			}
			g := GroupRow{}
			key := ""
			switch by {
			case ByFarmer:
				g.ID, g.Name = d.FarmerID, farmers[d.FarmerID].Label()
				key = g.Name
			case ByCentre:
				g.Name = centres[x.CentreID].Name
				key = g.Name
			case ByMilk:
				g.Name, key = MilkText(d.Milk), d.Milk
			default:
				g.Name = x.Date.Local().Format("Mon 2 Jan 2006")
				key = x.Date.Local().Format("2006-01-02")
			}
			if rows[key] == nil {
				rows[key], keys = &g, append(keys, key)
			}
			rows[key].add(d)
			total.add(d)
		}
		slices.Sort(keys)
		for _, k := range keys {
			out = append(out, *rows[k])
		}
		return nil
	})
	return out, total, err
}

// MilkText is the milk type in words.
func MilkText(milk string) string {
	switch milk {
	case Cow:
		return "Cow"
	case Buffalo:
		return "Buffalo"
	case Goat:
		return "Goat"
	}
	return "Mixed"
}

// MilkText is the milk type in words.
func (d Delivery) MilkText() string { return MilkText(d.Milk) }

// MilkText is the milk type in words.
func (f Farmer) MilkText() string { return MilkText(f.Milk) }

// MilkText is the milk type in words.
func (c Chart) MilkText() string { return MilkText(c.Milk) }

// days sums milk for each day in [from, to), days without milk included.
func (s *Service) days(tx *store.Tx, centreID int64, from, to time.Time) []DaySum {
	sums := map[int64]*Sum{}
	shifts := index(tx, s.shifts)
	for _, d := range s.deliveries.List(tx, nil) {
		x := shifts[d.ShiftID]
		if (centreID == 0 || x.CentreID == centreID) && within(x.Date, from, to) {
			if sums[x.Date.Unix()] == nil {
				sums[x.Date.Unix()] = &Sum{}
			}
			sums[x.Date.Unix()].add(d)
		}
	}
	var out []DaySum
	for d := from; d.Before(to); d = d.AddDate(0, 0, 1) {
		row := DaySum{Date: d}
		if x := sums[d.Unix()]; x != nil {
			row.Sum = *x
		}
		out = append(out, row)
	}
	return out
}

// Losses lists the loads that arrived in [from, to) with their total.
func (s *Service) Losses(centreID int64, from, to time.Time) ([]LoadRow, LoadTotal, error) {
	var out []LoadRow
	var t LoadTotal
	err := s.db.View(func(tx *store.Tx) error {
		out = s.loadRows(tx, func(l Load) bool {
			return l.Status != LoadOnRoad && (centreID == 0 || l.CentreID == centreID) && within(l.ArrivedAt, from, to)
		})
		for _, l := range out {
			t.Sent = round2(t.Sent + l.Sent.Litres)
			t.Lost = round2(t.Lost + l.Lost())
			t.Fat += l.LostFat()
			t.SNF += l.LostSNF()
		}
		return nil
	})
	slices.SortStableFunc(out, func(a, b LoadRow) int { return cmp.Compare(b.ArrivedAt.Unix(), a.ArrivedAt.Unix()) })
	return out, t, err
}

// LoadTotal adds up losses.
type LoadTotal struct {
	Sent, Lost, Fat, SNF float64
}

// Pct is lost / collected x 100.
func (t LoadTotal) Pct() float64 { return 100 * ratio(t.Lost, t.Sent) }
