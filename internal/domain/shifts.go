package domain

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/dairy-collection-management-app/internal/platform/audit"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/fault"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/store"
)

// Sum adds up accepted milk.
type Sum struct {
	Count    int
	Litres   float64
	Kg       float64
	FatKg    float64
	SNFKg    float64
	Amount   float64
	Rejected int
	Flagged  int
}

func (s *Sum) add(d Delivery) {
	switch d.Status {
	case Rejected:
		s.Rejected++
	case Accepted:
		s.Count++
		s.Litres = round2(s.Litres + d.Litres)
		s.Kg = round2(s.Kg + d.Kg)
		s.FatKg += d.FatKg()
		s.SNFKg += d.SNFKg()
		s.Amount = round2(s.Amount + d.Amount)
		if d.Flag != "" {
			s.Flagged++
		}
	}
}

// AvgFat is weighted by the weight of the milk: fat kg / kg x 100.
func (s Sum) AvgFat() float64 { return 100 * ratio(s.FatKg, s.Kg) }

// AvgSNF is weighted by the weight of the milk.
func (s Sum) AvgSNF() float64 { return 100 * ratio(s.SNFKg, s.Kg) }

// Rate is the average price of a litre.
func (s Sum) Rate() float64 { return ratio(s.Amount, s.Litres) }

func (s *Service) sum(tx *store.Tx, shiftID int64) Sum {
	var out Sum
	for _, d := range s.deliveries.List(tx, func(d Delivery) bool { return d.ShiftID == shiftID }) {
		out.add(d)
	}
	return out
}

// ShiftRow is a shift with its totals.
type ShiftRow struct {
	Shift
	Centre Centre
	Sum
}

// Difference is the dip less the litres on the receipts.
func (s ShiftRow) Difference() float64 { return round2(s.Dip - s.Litres) }

// StatusText is the state in words.
func (s ShiftRow) StatusText() string {
	switch {
	case s.Status == ShiftOpen:
		return "Open"
	case s.LoadID != 0:
		return "Collected by tanker"
	case s.Litres == 0:
		return "Closed, no milk"
	}
	return "Closed, in the tank"
}

// StatusKind is the badge colour.
func (s ShiftRow) StatusKind() string {
	switch {
	case s.Status == ShiftOpen:
		return "info"
	case s.LoadID != 0 || s.Litres == 0:
		return "muted"
	}
	return "good"
}

func (s *Service) shiftRows(tx *store.Tx, keep func(Shift) bool) []ShiftRow {
	centres := index(tx, s.centres)
	list := s.shifts.List(tx, keep)
	rows := make(map[int64]*ShiftRow, len(list))
	for _, x := range list {
		rows[x.ID] = &ShiftRow{Shift: x, Centre: centres[x.CentreID]}
	}
	for _, d := range s.deliveries.List(tx, nil) {
		if r := rows[d.ShiftID]; r != nil {
			r.Sum.add(d)
		}
	}
	out := make([]ShiftRow, 0, len(list))
	for _, x := range list {
		out = append(out, *rows[x.ID])
	}
	slices.SortStableFunc(out, func(a, b ShiftRow) int {
		return cmp.Or(b.Date.Compare(a.Date), cmp.Compare(b.Session, a.Session), cmp.Compare(a.Centre.Name, b.Centre.Name))
	})
	return out
}

// Shifts lists shifts of days in [from, to), newest first.
func (s *Service) Shifts(centreID int64, from, to time.Time) ([]ShiftRow, error) {
	var out []ShiftRow
	err := s.db.View(func(tx *store.Tx) error {
		out = s.shiftRows(tx, func(x Shift) bool { return (centreID == 0 || x.CentreID == centreID) && within(x.Date, from, to) })
		return nil
	})
	return out, err
}

// DeliveryRow is a delivery with its farmer and shift.
type DeliveryRow struct {
	Delivery
	Farmer Farmer
	Shift  Shift
	Centre Centre
	Unit   string // of the price
}

func (s *Service) deliveryRows(tx *store.Tx, keep func(Delivery) bool) []DeliveryRow {
	farmers, shifts, centres, charts := index(tx, s.farmers), index(tx, s.shifts), index(tx, s.centres), index(tx, s.charts)
	list := s.deliveries.List(tx, keep)
	out := make([]DeliveryRow, 0, len(list))
	for _, d := range slices.Backward(list) {
		shift := shifts[d.ShiftID]
		out = append(out, DeliveryRow{Delivery: d, Farmer: farmers[d.FarmerID], Shift: shift, Centre: centres[shift.CentreID], Unit: charts[d.ChartID].Unit})
	}
	return out
}

// ShiftView is everything on the page of a shift.
type ShiftView struct {
	ShiftRow
	Tank       float64 // litres in the tank from all shifts waiting there
	Deliveries []DeliveryRow
	Missing    []Farmer // brought milk to this session yesterday, not yet today
	History    []audit.Entry
}

// Free is the room left in the tank.
func (v ShiftView) Free() float64 { return max(0, round2(v.Centre.Capacity-v.Tank)) }

// tank adds up the milk at a centre that no tanker has taken.
func (s *Service) tank(tx *store.Tx, centreID int64) float64 {
	waiting := map[int64]bool{}
	for _, x := range s.shifts.List(tx, func(x Shift) bool { return x.CentreID == centreID && x.LoadID == 0 }) {
		waiting[x.ID] = true
	}
	total := 0.0
	for _, d := range s.deliveries.List(tx, func(d Delivery) bool { return waiting[d.ShiftID] && d.Status == Accepted }) {
		total += d.Litres
	}
	return round2(total)
}

// ShiftByID returns one shift.
func (s *Service) ShiftByID(id int64) (ShiftView, error) {
	var v ShiftView
	err := s.db.View(func(tx *store.Tx) error {
		rows := s.shiftRows(tx, func(x Shift) bool { return x.ID == id })
		if len(rows) == 0 {
			return store.ErrNotFound
		}
		v.ShiftRow = rows[0]
		v.Tank = s.tank(tx, v.CentreID)
		v.Deliveries = s.deliveryRows(tx, func(d Delivery) bool { return d.ShiftID == id })
		if v.Status == ShiftOpen {
			v.Missing = s.missing(tx, v.Shift)
		}
		v.History = s.audit.For(tx, "shift", id)
		return nil
	})
	return v, err
}

// missing lists farmers who came to the same session the day before.
func (s *Service) missing(tx *store.Tx, x Shift) []Farmer {
	before, found := s.shifts.First(tx, func(y Shift) bool {
		return y.CentreID == x.CentreID && y.Session == x.Session && y.Date.Equal(midnight(x.Date).AddDate(0, 0, -1))
	})
	if !found {
		return nil
	}
	here := map[int64]bool{}
	for _, d := range s.deliveries.List(tx, func(d Delivery) bool { return d.ShiftID == x.ID && d.Status != Void }) {
		here[d.FarmerID] = true
	}
	var out []Farmer
	for _, d := range s.deliveries.List(tx, func(d Delivery) bool { return d.ShiftID == before.ID && d.Status != Void }) {
		if here[d.FarmerID] {
			continue
		}
		here[d.FarmerID] = true
		if f, err := s.farmers.Get(tx, d.FarmerID); err == nil && f.Active {
			out = append(out, f)
		}
	}
	return out
}

// OpenShift starts a session. Clerks may open only recent days.
func (s *Service) OpenShift(actor string, centreID int64, date time.Time, session string, supervisor bool) (int64, error) {
	x := Shift{CentreID: centreID, Date: date, Session: session, Status: ShiftOpen, OpenedBy: actor}
	err := s.db.Update(func(tx *store.Tx) error {
		c, err := s.centres.Get(tx, centreID)
		if err != nil {
			return err
		}
		if !c.Active {
			return fault.Invalid("centre_id", "%s is not in use.", c.Name)
		}
		if date.After(Today()) {
			return fault.Invalid("date", "The day is in the future.")
		}
		if days := s.config(tx).ClerkDays; !supervisor && date.Before(Today().AddDate(0, 0, -int(days))) {
			return fault.Invalid("date", "Only a manager may open a shift for %s. Clerks may go back %d days.", day(date), days)
		}
		if _, dup := s.shifts.First(tx, func(y Shift) bool { return y.CentreID == centreID && y.Session == session && y.Date.Equal(date) }); dup {
			return fault.Invalid("", "The %s shift of %s at %s exists already.", strings.ToLower(x.SessionText()), day(date), c.Name)
		}
		if other, busy := s.shifts.First(tx, func(y Shift) bool { return y.CentreID == centreID && y.Status == ShiftOpen }); busy {
			return fault.Invalid("", "Close the shift %s first.", other.Title())
		}
		if r, paid := s.runOver(tx, date); paid {
			return fault.Invalid("date", "This day is already settled in the payment run %s.", r.Number())
		}
		if err := s.shifts.Insert(tx, &x); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "opened", "shift", x.ID, c.Name+", "+x.Title())
	})
	return x.ID, err
}

// runOver finds the approved payment run that covers a day.
func (s *Service) runOver(tx *store.Tx, date time.Time) (Run, bool) {
	return s.runs.First(tx, func(r Run) bool { return r.Status == RunApproved && !date.Before(r.From) && !date.After(r.To) })
}

// DeliveryInput is a new delivery or a correction.
type DeliveryInput struct {
	Farmer string // code
	Milk   string // "" = what the farmer usually brings
	Litres float64
	Fat    float64
	SNF    float64 // 0 = work it out from CLR
	CLR    float64
	Temp   float64
	Reject string // reason; the milk is turned away
	Second bool   // the farmer comes a second time
	Ref    string
}

// AddDelivery records milk brought to an open shift. A known reference
// returns the first delivery and changes nothing.
func (s *Service) AddDelivery(actor string, shiftID int64, in DeliveryInput) (saved Delivery, repeated bool, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		saved, repeated, err = s.putDelivery(tx, actor, shiftID, in)
		return err
	})
	return saved, repeated, err
}

func (s *Service) putDelivery(tx *store.Tx, actor string, shiftID int64, in DeliveryInput) (Delivery, bool, error) {
	var d Delivery
	if in.Ref != "" {
		if old, dup := s.deliveries.First(tx, func(d Delivery) bool { return d.Ref == in.Ref }); dup {
			return old, true, nil
		}
	}
	shift, err := s.shifts.Get(tx, shiftID)
	if err != nil {
		return d, false, err
	}
	if shift.Status != ShiftOpen {
		return d, false, fault.Invalid("", "The shift is closed.")
	}
	f, ok := s.farmers.First(tx, func(f Farmer) bool { return f.Code == code(in.Farmer) })
	if !ok || !f.Active {
		return d, false, fault.Invalid("farmer", "There is no active farmer with the code %s.", code(in.Farmer))
	}
	if f.CentreID != shift.CentreID {
		c, _ := s.centres.Get(tx, f.CentreID)
		return d, false, fault.Invalid("farmer", "%s belongs to %s.", f.Name, c.Name)
	}
	d = Delivery{ShiftID: shiftID, FarmerID: f.ID, Milk: cmp.Or(in.Milk, f.Milk), Ref: in.Ref, By: actor}
	if old, dup := s.deliveries.First(tx, func(x Delivery) bool {
		return x.ShiftID == shiftID && x.FarmerID == f.ID && x.Milk == d.Milk && x.Status == Accepted
	}); dup && !in.Second && in.Reject == "" {
		return d, false, fault.Invalid("farmer", "%s has already delivered %s litres in this shift (%s). Tick \"second delivery\" if this is more milk.", f.Name, strconv.FormatFloat(old.Litres, 'f', -1, 64), old.Number())
	}
	if err := s.price(tx, &d, shift, in); err != nil {
		return d, false, err
	}
	if err := s.deliveries.Insert(tx, &d); err != nil {
		return d, false, err
	}
	return d, false, s.audit.Add(tx, actor, d.Status, "delivery", d.ID, d.summary(f))
}

func (d Delivery) summary(f Farmer) string {
	text := fmt.Sprintf("%s, %g l %s, fat %g, SNF %g", f.Label(), d.Litres, d.Milk, d.Fat, d.SNF)
	if d.Status == Rejected {
		return text + ", " + d.Reason
	}
	return text + fmt.Sprintf(", rate %.2f, amount %.2f", d.Rate, d.Amount)
}

// price checks the readings, works out SNF, weight, rate and amount, and marks
// what looks unusual.
func (s *Service) price(tx *store.Tx, d *Delivery, shift Shift, in DeliveryInput) error {
	cfg := s.config(tx)
	d.Litres, d.Fat, d.SNF, d.CLR, d.Temp = round2(in.Litres), round2(in.Fat), round2(in.SNF), in.CLR, in.Temp
	d.Rate, d.Amount, d.ChartID, d.Flag, d.Reason = 0, 0, 0, "", in.Reject
	if d.Litres <= 0 {
		return fault.Invalid("litres", "Enter the litres.")
	}
	if d.SNF == 0 && d.CLR > 0 {
		d.SNF = cfg.SNF(d.CLR, d.Fat)
	}
	density := cfg.Density
	if d.CLR > 0 {
		density = 1 + d.CLR/1000
	}
	d.Kg = round2(d.Litres * density)
	if in.Reject != "" {
		d.Status = Rejected
		return nil
	}
	d.Status = Accepted
	if d.Fat < 0.5 || d.Fat > 15 {
		return fault.Invalid("fat", "Fat must be between 0.5 and 15 %%.")
	}
	if d.SNF < 3 || d.SNF > 14 {
		return fault.Invalid("snf", "SNF is %g %%. Enter SNF between 3 and 14 %%, or the lactometer reading.", d.SNF)
	}
	chart, ok := s.chartFor(tx, d.Milk, shift.Date)
	if !ok {
		return fault.Invalid("milk", "There is no approved price chart for %s milk on %s.", d.Milk, day(shift.Date))
	}
	rate, err := chart.RateFor(d.Fat, d.SNF)
	if err != nil {
		return err
	}
	d.ChartID, d.Rate = chart.ID, rate
	quantity := d.Litres
	if chart.Unit == PerKg {
		quantity = d.Kg
	}
	d.Amount = round2(quantity * rate)
	centre, err := s.centres.Get(tx, shift.CentreID)
	if err != nil {
		return err
	}
	if shift.LoadID == 0 {
		inTank := s.tank(tx, shift.CentreID)
		if d.ID != 0 { // a correction replaces its own litres
			if old, err := s.deliveries.Get(tx, d.ID); err == nil && old.Status == Accepted {
				inTank -= old.Litres
			}
		}
		if inTank+d.Litres > centre.Capacity+0.001 {
			return fault.Invalid("litres", "The tank holds %g litres and has %g in it. There is no room for %g more.", centre.Capacity, round2(inTank), d.Litres)
		}
	}
	d.Flag = strings.Join(s.unusual(tx, *d, cfg), "; ")
	return nil
}

// unusual compares a delivery with the average of the farmer's last ten of the
// same milk. Fewer than three are no basis.
func (s *Service) unusual(tx *store.Tx, d Delivery, cfg Settings) []string {
	var out []string
	if cfg.MaxTemp > 0 && d.Temp > cfg.MaxTemp {
		out = append(out, fmt.Sprintf("%g °C is warmer than %g °C", d.Temp, cfg.MaxTemp))
	}
	last := s.deliveries.List(tx, func(x Delivery) bool {
		return x.FarmerID == d.FarmerID && x.Milk == d.Milk && x.Status == Accepted && x.ID != d.ID
	})
	last = last[max(0, len(last)-10):]
	if len(last) < 3 || cfg.Deviation <= 0 {
		return out
	}
	litres, fat, snf := 0.0, 0.0, 0.0
	for _, x := range last {
		litres, fat, snf = litres+x.Litres, fat+x.Fat, snf+x.SNF
	}
	n := float64(len(last))
	check := func(name string, v, avg, limit float64) {
		if off := 100 * (v - avg) / avg; math.Abs(off) > limit {
			out = append(out, fmt.Sprintf("%s %g is %+.0f %% from the usual %.2f", name, v, off, avg))
		}
	}
	check("Litres", d.Litres, litres/n, cfg.Deviation)
	check("Fat", d.Fat, fat/n, cfg.Deviation)
	check("SNF", d.SNF, snf/n, cfg.Deviation/3) // SNF moves much less than fat
	return out
}

// DeliveryView is a delivery with its history.
type DeliveryView struct {
	DeliveryRow
	Chart   Chart
	Top     string
	History []audit.Entry
}

// DeliveryByID returns one delivery.
func (s *Service) DeliveryByID(id int64) (DeliveryView, error) {
	var v DeliveryView
	err := s.db.View(func(tx *store.Tx) error {
		rows := s.deliveryRows(tx, func(d Delivery) bool { return d.ID == id })
		if len(rows) == 0 {
			return store.ErrNotFound
		}
		v.DeliveryRow, v.Top = rows[0], s.config(tx).ReceiptTop
		if v.ChartID != 0 {
			v.Chart, _ = s.charts.Get(tx, v.ChartID)
		}
		v.History = s.audit.For(tx, "delivery", id)
		return nil
	})
	return v, err
}

// changeable loads a delivery that may still be corrected.
func (s *Service) changeable(tx *store.Tx, id int64, supervisor bool) (Delivery, Shift, error) {
	d, err := s.deliveries.Get(tx, id)
	if err != nil {
		return d, Shift{}, err
	}
	shift, err := s.shifts.Get(tx, d.ShiftID)
	switch {
	case err != nil:
	case d.Status == Void:
		err = fault.Invalid("", "%s is void.", d.Number())
	case d.RunID != 0:
		err = fault.Invalid("", "%s is settled. Book the difference as a bonus or a deduction on the farmer's account.", d.Number())
	case shift.Status == ShiftClosed && !supervisor:
		err = fault.Invalid("", "The shift is closed. Ask a manager to correct the entry.")
	}
	return d, shift, err
}

// CorrectDelivery changes the readings of a delivery. Farmer and shift stay.
func (s *Service) CorrectDelivery(actor string, id int64, in DeliveryInput, why string, supervisor bool) error {
	return s.db.Update(func(tx *store.Tx) error {
		d, shift, err := s.changeable(tx, id, supervisor)
		if err != nil {
			return err
		}
		before := fmt.Sprintf("%g l, fat %g, SNF %g, %.2f", d.Litres, d.Fat, d.SNF, d.Amount)
		if in.Milk != "" {
			d.Milk = in.Milk
		}
		if err := s.price(tx, &d, shift, in); err != nil {
			return err
		}
		if err := s.deliveries.Update(tx, &d); err != nil {
			return err
		}
		f, err := s.farmers.Get(tx, d.FarmerID)
		if err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "corrected", "delivery", id, "was "+before+"; now "+d.summary(f)+"; "+why)
	})
}

// VoidDelivery cancels an entry made by mistake.
func (s *Service) VoidDelivery(actor string, id int64, why string, supervisor bool) error {
	return s.db.Update(func(tx *store.Tx) error {
		d, _, err := s.changeable(tx, id, supervisor)
		if err != nil {
			return err
		}
		d.Status, d.Reason = Void, why
		if err := s.deliveries.Update(tx, &d); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "void", "delivery", id, why)
	})
}

// CloseShift ends a session with the litres measured in the tank for it. A
// difference above the loss limit needs a note.
func (s *Service) CloseShift(actor string, id int64, dip float64, note string) error {
	return s.db.Update(func(tx *store.Tx) error {
		x, err := s.shifts.Get(tx, id)
		if err != nil {
			return err
		}
		if x.Status != ShiftOpen {
			return fault.Invalid("", "The shift is already closed.")
		}
		total := s.sum(tx, id)
		off := 100 * ratio(math.Abs(dip-total.Litres), total.Litres)
		if (off > s.config(tx).LossLimit || (total.Litres == 0 && dip > 0)) && note == "" {
			return fault.Invalid("note", "The receipts add up to %.2f litres, the measured quantity differs by %+.2f. Explain the difference.", total.Litres, dip-total.Litres)
		}
		x.Status, x.Dip, x.Note, x.ClosedBy, x.ClosedAt = ShiftClosed, round2(dip), note, actor, time.Now().UTC()
		if err := s.shifts.Update(tx, &x); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "closed", "shift", id, fmt.Sprintf("receipts %.2f l, measured %.2f l %s", total.Litres, dip, note))
	})
}

// ReopenShift lets the clerk enter forgotten milk.
func (s *Service) ReopenShift(actor string, id int64, reason string) error {
	return s.db.Update(func(tx *store.Tx) error {
		x, err := s.shifts.Get(tx, id)
		if err != nil {
			return err
		}
		if x.Status == ShiftOpen {
			return fault.Invalid("", "The shift is open.")
		}
		if x.LoadID != 0 {
			return fault.Invalid("", "The tanker has already taken this milk.")
		}
		if r, paid := s.runOver(tx, x.Date); paid {
			return fault.Invalid("", "This day is already settled in the payment run %s.", r.Number())
		}
		if other, busy := s.shifts.First(tx, func(y Shift) bool { return y.CentreID == x.CentreID && y.Status == ShiftOpen }); busy {
			return fault.Invalid("", "Close the shift %s first.", other.Title())
		}
		x.Status, x.ClosedAt, x.ClosedBy = ShiftOpen, time.Time{}, ""
		if err := s.shifts.Update(tx, &x); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "reopened", "shift", id, reason)
	})
}

// ImportDeliveries reads the file of a collection unit into an open shift.
// Columns: farmer, litres, fat, and snf or clr; optional milk, temp and
// reference. Everything is taken or nothing.
func (s *Service) ImportDeliveries(actor string, shiftID int64, raw []byte) (added, repeated int, err error) {
	rows, err := csvRows(raw)
	if err != nil {
		return 0, 0, err
	}
	at := map[string]int{}
	for i, h := range rows[0] {
		at[strings.ToLower(h)] = i
	}
	for _, need := range []string{"farmer", "litres", "fat"} {
		if _, ok := at[need]; !ok {
			return 0, 0, fault.Invalid("file", "The first line must name the column %q.", need)
		}
	}
	_, hasSNF := at["snf"]
	_, hasCLR := at["clr"]
	if !hasSNF && !hasCLR {
		return 0, 0, fault.Invalid("file", "The first line must name the column \"snf\" or \"clr\".")
	}
	err = s.db.Update(func(tx *store.Tx) error {
		added, repeated = 0, 0
		for n, row := range rows[1:] {
			cell := func(name string) string {
				if i, ok := at[name]; ok && i < len(row) {
					return row[i]
				}
				return ""
			}
			bad := ""
			number := func(name string) float64 {
				text := cell(name)
				if text == "" {
					return 0
				}
				v, err := strconv.ParseFloat(text, 64)
				if err != nil || v < 0 || v > 100_000 {
					bad = fmt.Sprintf("%s %q is not a valid number", name, text)
					return 0
				}
				return v
			}
			in := DeliveryInput{
				Farmer: cell("farmer"), Milk: strings.ToLower(cell("milk")), Ref: cell("reference"),
				Litres: number("litres"), Fat: number("fat"), SNF: number("snf"), CLR: number("clr"), Temp: number("temp"),
			}
			if in.Milk != "" && !slices.Contains([]string{Cow, Buffalo, Goat, Mixed}, in.Milk) {
				bad = fmt.Sprintf("milk %q is not known", in.Milk)
			}
			if in.CLR > 45 || in.Temp > 60 || len(in.Ref) > 60 {
				bad = "clr, temp or reference is out of range"
			}
			if bad != "" {
				return fault.Invalid("file", "Line %d: %s.", n+2, bad)
			}
			_, again, err := s.putDelivery(tx, actor, shiftID, in)
			if f, ok := fault.As(err); ok {
				return fault.Invalid("file", "Line %d: %s", n+2, f.Message)
			}
			if err != nil {
				return err
			}
			if again {
				repeated++
			} else {
				added++
			}
		}
		return nil
	})
	return added, repeated, err
}

// DeliveryByRef finds a delivery by the reference of the unit that sent it.
func (s *Service) DeliveryByRef(ref string) (d Delivery, found bool, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		d, found = s.deliveries.First(tx, func(d Delivery) bool { return d.Ref == ref })
		return nil
	})
	return d, found, err
}

// OpenShiftAt finds the open shift of a centre by the centre's code.
func (s *Service) OpenShiftAt(centre string) (Shift, error) {
	var out Shift
	err := s.db.View(func(tx *store.Tx) error {
		c, ok := s.centres.First(tx, func(c Centre) bool { return c.Code == code(centre) })
		if !ok {
			return fault.Invalid("centre", "There is no centre with the code %q.", centre)
		}
		if out, ok = s.shifts.First(tx, func(x Shift) bool { return x.CentreID == c.ID && x.Status == ShiftOpen }); !ok {
			return fault.Invalid("centre", "No shift is open at %s.", c.Name)
		}
		return nil
	})
	return out, err
}
