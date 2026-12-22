package domain

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"

	"zenvosoft.com/dairy-collection-management-app/internal/platform/audit"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/fault"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/store"
)

// LoadRow is a tanker load with the milk that was collected for it.
type LoadRow struct {
	Load
	Centre Centre
	Sent   Sum // from the farmers' receipts
}

// Lost is receipts less what the dairy weighed in, in litres. A refused load
// is lost in full.
func (l LoadRow) Lost() float64 {
	switch l.Status {
	case LoadReceived:
		return round2(l.Sent.Litres - l.Load.Litres)
	case LoadRefused:
		return l.Sent.Litres
	}
	return 0
}

// LostPct is lost / collected x 100.
func (l LoadRow) LostPct() float64 { return 100 * ratio(l.Lost(), l.Sent.Litres) }

// plantKg converts the dairy's litres with the density of the milk collected.
func (l LoadRow) plantKg() float64 { return l.Load.Litres * ratio(l.Sent.Kg, l.Sent.Litres) }

// LostFat is the fat paid to farmers less the fat the dairy found, in kg.
func (l LoadRow) LostFat() float64 {
	if l.Status == LoadReceived {
		return l.Sent.FatKg - l.plantKg()*l.Load.Fat/100
	}
	if l.Status == LoadRefused {
		return l.Sent.FatKg
	}
	return 0
}

// LostSNF is the same for solids-not-fat.
func (l LoadRow) LostSNF() float64 {
	if l.Status == LoadReceived {
		return l.Sent.SNFKg - l.plantKg()*l.Load.SNF/100
	}
	if l.Status == LoadRefused {
		return l.Sent.SNFKg
	}
	return 0
}

func (s *Service) loadRows(tx *store.Tx, keep func(Load) bool) []LoadRow {
	centres := index(tx, s.centres)
	list := s.loads.List(tx, keep)
	rows := map[int64]*LoadRow{}
	for _, l := range list {
		rows[l.ID] = &LoadRow{Load: l, Centre: centres[l.CentreID]}
	}
	shifts := map[int64]int64{}
	for _, x := range s.shifts.List(tx, func(x Shift) bool { return x.LoadID != 0 }) {
		shifts[x.ID] = x.LoadID
	}
	for _, d := range s.deliveries.List(tx, nil) {
		if r := rows[shifts[d.ShiftID]]; r != nil {
			r.Sent.add(d)
		}
	}
	out := make([]LoadRow, 0, len(list))
	for _, l := range slices.Backward(list) {
		out = append(out, *rows[l.ID])
	}
	return out
}

// Loads lists tanker loads that left on days in [from, to), newest first.
func (s *Service) Loads(centreID int64, from, to time.Time) ([]LoadRow, error) {
	var out []LoadRow
	err := s.db.View(func(tx *store.Tx) error {
		out = s.loadRows(tx, func(l Load) bool { return (centreID == 0 || l.CentreID == centreID) && within(l.LeftAt, from, to) })
		return nil
	})
	return out, err
}

// LoadView is everything on the page of a load.
type LoadView struct {
	LoadRow
	Shifts  []ShiftRow
	Limit   float64 // percent of litres that may be lost
	History []audit.Entry
}

// LoadByID returns one load.
func (s *Service) LoadByID(id int64) (LoadView, error) {
	var v LoadView
	err := s.db.View(func(tx *store.Tx) error {
		rows := s.loadRows(tx, func(l Load) bool { return l.ID == id })
		if len(rows) == 0 {
			return store.ErrNotFound
		}
		v.LoadRow, v.Limit = rows[0], s.config(tx).LossLimit
		v.Shifts = s.shiftRows(tx, func(x Shift) bool { return x.LoadID == id })
		v.History = s.audit.For(tx, "load", id)
		return nil
	})
	return v, err
}

// Waiting lists the closed shifts whose milk is in the tank, oldest first.
func (s *Service) Waiting(centreID int64) ([]ShiftRow, error) {
	var out []ShiftRow
	err := s.db.View(func(tx *store.Tx) error {
		for _, x := range s.shiftRows(tx, func(x Shift) bool {
			return x.LoadID == 0 && x.Status == ShiftClosed && (centreID == 0 || x.CentreID == centreID)
		}) {
			if x.Litres > 0 {
				out = append(out, x)
			}
		}
		slices.Reverse(out)
		return nil
	})
	return out, err
}

// SendLoad fills a tanker with the milk of the chosen shifts. A shift leaves
// as a whole, so that the dairy's figures can be compared with the receipts.
func (s *Service) SendLoad(actor string, in Load, shiftIDs []int64) (int64, error) {
	if len(shiftIDs) == 0 {
		return 0, fault.Invalid("", "Tick the shifts whose milk the tanker takes.")
	}
	if in.LeftAt.After(time.Now().Add(5 * time.Minute)) {
		return 0, fault.Invalid("left_at", "The time is in the future.")
	}
	err := s.db.Update(func(tx *store.Tx) error {
		in.Status = LoadOnRoad
		in.LeftAt = in.LeftAt.UTC()
		total := 0.0
		var shifts []Shift
		for _, id := range shiftIDs {
			x, err := s.shifts.Get(tx, id)
			if err != nil {
				return err
			}
			if x.Status != ShiftClosed || x.LoadID != 0 {
				return fault.Invalid("", "The milk of %s is not ready for a tanker.", x.Title())
			}
			if len(shifts) == 0 {
				in.CentreID = x.CentreID
			} else if x.CentreID != in.CentreID {
				return fault.Invalid("", "Make one load for each centre.")
			}
			shifts = append(shifts, x)
			total += s.sum(tx, id).Litres
		}
		if in.Dip > total*1.05 {
			return fault.Invalid("dip", "%g litres are more than was collected in these shifts (%g).", in.Dip, round2(total))
		}
		if err := s.loads.Insert(tx, &in); err != nil {
			return err
		}
		for _, x := range shifts {
			x.LoadID = in.ID
			if err := s.shifts.Update(tx, &x); err != nil {
				return err
			}
		}
		return s.audit.Add(tx, actor, "sent", "load", in.ID, fmt.Sprintf("%s, %d shifts, receipts %g l, measured %g l", in.Tanker, len(shifts), round2(total), in.Dip))
	})
	return in.ID, err
}

// ReceiveLoad books the dairy's figures, or its refusal.
func (s *Service) ReceiveLoad(actor string, id int64, in Load, refused bool) error {
	return s.db.Update(func(tx *store.Tx) error {
		l, err := s.loads.Get(tx, id)
		if err != nil {
			return err
		}
		if l.Status != LoadOnRoad {
			return fault.Invalid("", "%s has already arrived.", l.Number())
		}
		if in.ArrivedAt.Before(l.LeftAt) || in.ArrivedAt.After(time.Now().Add(5*time.Minute)) {
			return fault.Invalid("arrived_at", "The arrival must be after the departure and not in the future.")
		}
		row := s.loadRows(tx, func(x Load) bool { return x.ID == id })[0]
		l.Status = LoadReceived
		if refused {
			l.Status = LoadRefused
			if in.Note == "" {
				return fault.Invalid("note", "Write down why the dairy refused the milk.")
			}
			in.Litres, in.Fat, in.SNF = 0, 0, 0
		} else {
			if in.Litres <= 0 || in.Fat <= 0 || in.SNF <= 0 {
				return fault.Invalid("litres", "Enter the litres, fat and SNF of the dairy.")
			}
			off := 100 * ratio(math.Abs(row.Sent.Litres-in.Litres), row.Sent.Litres)
			if off > s.config(tx).LossLimit && in.Note == "" {
				return fault.Invalid("note", "The dairy's quantity differs by %.1f %% from the receipts (%g litres). Write down what you found.", off, row.Sent.Litres)
			}
		}
		l.ArrivedAt, l.Litres, l.Fat, l.SNF, l.Slip, l.Note = in.ArrivedAt.UTC(), round2(in.Litres), in.Fat, in.SNF, in.Slip, in.Note
		if err := s.loads.Update(tx, &l); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, l.Status, "load", id, fmt.Sprintf("%g l, fat %g, SNF %g %s", l.Litres, l.Fat, l.SNF, l.Note))
	})
}

// RecallLoad undoes a load that never left, so its shifts wait again.
func (s *Service) RecallLoad(actor string, id int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		l, err := s.loads.Get(tx, id)
		if err != nil {
			return err
		}
		if l.Status != LoadOnRoad {
			return fault.Invalid("", "%s has already arrived.", l.Number())
		}
		for _, x := range s.shifts.List(tx, func(x Shift) bool { return x.LoadID == id }) {
			x.LoadID = 0
			if err := s.shifts.Update(tx, &x); err != nil {
				return err
			}
		}
		if err := s.loads.Delete(tx, id); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "recalled", "load", id, l.Tanker)
	})
}

// CentreState is a centre on the dashboard.
type CentreState struct {
	Centre
	Tank    float64
	Fill    float64 // percent
	Open    *ShiftView
	Oldest  time.Time // when the oldest waiting milk was closed
	TooLong bool
}

// Dashboard is the state of the collection at this moment.
type Dashboard struct {
	Centres []CentreState
	OnRoad  []LoadRow
	Flagged []DeliveryRow // unusual milk of the last three days
	Due     float64
	DueN    int
	Unpaid  float64
	Owed    float64
	Days    []DaySum
	NoChart []string
	Empty   bool
}

// DaySum is the milk of one day.
type DaySum struct {
	Date time.Time
	Sum
}

// DashboardData collects the start page.
func (s *Service) DashboardData() (Dashboard, error) {
	var d Dashboard
	err := s.db.View(func(tx *store.Tx) error {
		cfg := s.config(tx)
		for _, c := range s.centres.List(tx, func(c Centre) bool { return c.Active }) {
			x := CentreState{Centre: c, Tank: s.tank(tx, c.ID)}
			x.Fill = 100 * ratio(x.Tank, c.Capacity)
			for _, r := range s.shiftRows(tx, func(y Shift) bool { return y.CentreID == c.ID && y.LoadID == 0 }) {
				if r.Status == ShiftOpen {
					x.Open = &ShiftView{ShiftRow: r, Missing: s.missing(tx, r.Shift)}
				} else if r.Litres > 0 && (x.Oldest.IsZero() || r.ClosedAt.Before(x.Oldest)) {
					x.Oldest = r.ClosedAt
				}
			}
			x.TooLong = !x.Oldest.IsZero() && cfg.WaitLimit > 0 && time.Since(x.Oldest) > time.Duration(cfg.WaitLimit)*time.Hour
			d.Centres = append(d.Centres, x)
		}
		slices.SortStableFunc(d.Centres, func(a, b CentreState) int { return cmp.Compare(a.Name, b.Name) })
		d.OnRoad = s.loadRows(tx, func(l Load) bool { return l.Status == LoadOnRoad })
		dates := s.shiftDates(tx)
		d.Flagged = s.deliveryRows(tx, func(x Delivery) bool {
			return x.Flag != "" && x.Status == Accepted && !dates[x.ShiftID].Before(Today().AddDate(0, 0, -2))
		})
		d.Flagged = d.Flagged[:min(15, len(d.Flagged))]
		for _, f := range s.farmerRows(tx, nil) {
			d.Unpaid = round2(d.Unpaid + f.Unpaid)
			d.Owed = round2(d.Owed + f.Owes)
		}
		for _, x := range s.slips.List(tx, func(x Slip) bool { return x.Status != SlipPaid }) {
			d.Due = round2(d.Due + x.Net)
			d.DueN++
		}
		d.Days = s.days(tx, 0, Today().AddDate(0, 0, -13), Today().AddDate(0, 0, 1))
		milks := map[string]bool{}
		for _, f := range s.farmers.List(tx, func(f Farmer) bool { return f.Active }) {
			milks[f.Milk] = true
		}
		for _, m := range []string{Cow, Buffalo, Goat, Mixed} {
			if _, ok := s.chartFor(tx, m, Today()); milks[m] && !ok {
				d.NoChart = append(d.NoChart, m)
			}
		}
		d.Empty = len(milks) == 0
		return nil
	})
	return d, err
}
