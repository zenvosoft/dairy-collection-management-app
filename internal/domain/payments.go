package domain

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"zenvosoft.com/dairy-collection-management-app/internal/platform/audit"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/fault"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/store"
)

// SlipRow is a slip with its farmer and run.
type SlipRow struct {
	Slip
	Farmer Farmer
	Run    Run
}

func (s *Service) slipRows(tx *store.Tx, keep func(Slip) bool) []SlipRow {
	farmers, runs := index(tx, s.farmers), index(tx, s.runs)
	list := s.slips.List(tx, keep)
	out := make([]SlipRow, 0, len(list))
	for _, x := range list {
		out = append(out, SlipRow{x, farmers[x.FarmerID], runs[x.RunID]})
	}
	return out
}

// RunRow is a payment run with its totals.
type RunRow struct {
	Run
	Slips    []SlipRow
	Litres   float64
	Milk     float64
	Bonus    float64
	Deducted float64
	Net      float64
	Paid     float64
	Open     int // slips not paid
}

// StatusText is the state in words.
func (r RunRow) StatusText() string {
	switch {
	case r.Status == RunDraft:
		return "Draft"
	case r.Open > 0:
		return "To pay"
	}
	return "Paid"
}

// StatusKind is the badge colour.
func (r RunRow) StatusKind() string {
	switch r.StatusText() {
	case "Draft":
		return "info"
	case "To pay":
		return "warn"
	}
	return "good"
}

// runRow collects the slips of a run. A draft is worked out anew each time.
func (s *Service) runRow(tx *store.Tx, r Run) RunRow {
	row := RunRow{Run: r}
	if r.Status == RunDraft {
		farmers := index(tx, s.farmers)
		for _, x := range s.settle(tx, r) {
			row.Slips = append(row.Slips, SlipRow{x, farmers[x.FarmerID], r})
		}
	} else {
		row.Slips = s.slipRows(tx, func(x Slip) bool { return x.RunID == r.ID })
	}
	slices.SortStableFunc(row.Slips, func(a, b SlipRow) int { return cmp.Compare(a.Farmer.Code, b.Farmer.Code) })
	for _, x := range row.Slips {
		row.Litres = round2(row.Litres + x.Litres)
		row.Milk = round2(row.Milk + x.Milk)
		row.Bonus = round2(row.Bonus + x.Bonus)
		row.Deducted = round2(row.Deducted + x.Deducted)
		row.Net = round2(row.Net + x.Net)
		if x.Status == SlipPaid {
			row.Paid = round2(row.Paid + x.Net)
		} else {
			row.Open++
		}
	}
	return row
}

// settle works out the slips of a run:
//
//	net = milk + bonus - deductions
//
// Deductions are taken oldest first, an advance at most by its instalment, and
// all together at most MaxDeduct percent of milk + bonus. What is not taken
// stays on the account for the next run.
func (s *Service) settle(tx *store.Tx, r Run) []Slip {
	limit := s.config(tx).MaxDeduct
	dates := s.shiftDates(tx)
	slips := map[int64]*Slip{}
	slip := func(farmerID int64) *Slip {
		if slips[farmerID] == nil {
			slips[farmerID] = &Slip{RunID: r.ID, FarmerID: farmerID}
		}
		return slips[farmerID]
	}
	for _, d := range s.deliveries.List(tx, func(d Delivery) bool {
		return d.Status == Accepted && d.RunID == 0 && !dates[d.ShiftID].Before(r.From) && !dates[d.ShiftID].After(r.To)
	}) {
		x := slip(d.FarmerID)
		x.Deliveries++
		x.Litres = round2(x.Litres + d.Litres)
		x.Kg = round2(x.Kg + d.Kg)
		x.FatKg = x.FatKg + d.FatKg()
		x.SNFKg = x.SNFKg + d.SNFKg()
		x.Milk = round2(x.Milk + d.Amount)
	}
	charges := s.charges.List(tx, func(c Charge) bool { return c.Remaining() > 0 && !c.Date.After(r.To) })
	slices.SortStableFunc(charges, func(a, b Charge) int { return a.Date.Compare(b.Date) })
	for _, c := range charges {
		if c.Kind == ChargeBonus {
			x := slip(c.FarmerID)
			x.Bonus = round2(x.Bonus + c.Remaining())
			x.Items = append(x.Items, SlipItem{ChargeID: c.ID, Kind: c.Kind, Note: c.Note, Amount: c.Remaining()})
		}
	}
	for _, c := range charges {
		x := slips[c.FarmerID]
		if c.Kind == ChargeBonus || x == nil {
			continue // no milk this time: the debt waits
		}
		room := round2((x.Milk+x.Bonus)*limit/100 - x.Deducted)
		take := c.Remaining()
		if c.Instalment > 0 {
			take = min(take, c.Instalment)
		}
		take = round2(min(take, room))
		if take <= 0 {
			continue
		}
		x.Deducted = round2(x.Deducted + take)
		x.Items = append(x.Items, SlipItem{ChargeID: c.ID, Kind: c.Kind, Note: c.Note, Amount: -take, Left: round2(c.Remaining() - take)})
	}
	out := make([]Slip, 0, len(slips))
	for _, x := range slips {
		x.Net = round2(x.Milk + x.Bonus - x.Deducted)
		out = append(out, *x)
	}
	slices.SortFunc(out, func(a, b Slip) int { return cmp.Compare(a.FarmerID, b.FarmerID) })
	return out
}

// Runs lists payment runs, newest first.
func (s *Service) Runs() ([]RunRow, error) {
	var out []RunRow
	err := s.db.View(func(tx *store.Tx) error {
		for _, r := range s.runs.List(tx, nil) {
			out = append(out, s.runRow(tx, r))
		}
		return nil
	})
	slices.SortStableFunc(out, func(a, b RunRow) int { return b.From.Compare(a.From) })
	return out, err
}

// RunView is everything on the page of a run.
type RunView struct {
	RunRow
	Problems []string // stop the approval
	Older    Sum      // milk from before the period that no run has paid
	History  []audit.Entry
}

func (s *Service) problems(tx *store.Tx, r Run) []string {
	var out []string
	if r.To.After(Today()) {
		out = append(out, "The period has not ended yet.")
	}
	centres := index(tx, s.centres)
	for _, x := range s.shifts.List(tx, func(x Shift) bool {
		return x.Status == ShiftOpen && !x.Date.Before(r.From) && !x.Date.After(r.To)
	}) {
		out = append(out, fmt.Sprintf("The shift %s at %s is still open.", x.Title(), centres[x.CentreID].Name))
	}
	return out
}

// RunByID returns one payment run.
func (s *Service) RunByID(id int64) (RunView, error) {
	var v RunView
	err := s.db.View(func(tx *store.Tx) error {
		r, err := s.runs.Get(tx, id)
		if err != nil {
			return err
		}
		v.RunRow = s.runRow(tx, r)
		if r.Status == RunDraft {
			v.Problems = s.problems(tx, r)
			dates := s.shiftDates(tx)
			for _, d := range s.deliveries.List(tx, func(d Delivery) bool { return d.RunID == 0 && dates[d.ShiftID].Before(r.From) }) {
				if d.Status == Accepted {
					v.Older.add(d)
				}
			}
		}
		v.History = s.audit.For(tx, "run", id)
		return nil
	})
	return v, err
}

// NextPeriod proposes the days after the last run up to yesterday.
func (s *Service) NextPeriod() (from, to time.Time, err error) {
	to = Today().AddDate(0, 0, -1)
	from = to.AddDate(0, 0, -9)
	err = s.db.View(func(tx *store.Tx) error {
		var last time.Time
		for _, r := range s.runs.List(tx, nil) {
			if r.To.After(last) {
				last = r.To
			}
		}
		if !last.IsZero() {
			from = midnight(last).AddDate(0, 0, 1)
			if to.Before(from) {
				to = from
			}
		}
		return nil
	})
	return from, to, err
}

// CreateRun starts a payment for a period.
func (s *Service) CreateRun(actor string, from, to time.Time, note string) (int64, error) {
	r := Run{From: from, To: to, Status: RunDraft, Note: note}
	if to.Before(from) {
		return 0, fault.Invalid("to", "The period ends before it starts.")
	}
	if to.Sub(from) > 100*24*time.Hour {
		return 0, fault.Invalid("to", "A period can have at most 100 days.")
	}
	err := s.db.Update(func(tx *store.Tx) error {
		if other, hit := s.runs.First(tx, func(x Run) bool { return !x.To.Before(from) && !x.From.After(to) }); hit {
			return fault.Invalid("from", "The period overlaps %s (%s to %s).", other.Number(), day(other.From), day(other.To))
		}
		if err := s.runs.Insert(tx, &r); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "created", "run", r.ID, day(from)+" to "+day(to))
	})
	return r.ID, err
}

// DeleteRun removes a draft.
func (s *Service) DeleteRun(actor string, id int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		r, err := s.runs.Get(tx, id)
		if err != nil {
			return err
		}
		if r.Status != RunDraft {
			return fault.Invalid("", "%s is approved. Withdraw the approval first.", r.Number())
		}
		if err := s.runs.Delete(tx, id); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "deleted", "run", id, "draft")
	})
}

// ApproveRun fixes the slips, marks the milk as settled and takes the
// deductions off the accounts.
func (s *Service) ApproveRun(actor string, id int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		r, err := s.runs.Get(tx, id)
		if err != nil {
			return err
		}
		if r.Status != RunDraft {
			return fault.Invalid("", "%s is already approved.", r.Number())
		}
		if why := s.problems(tx, r); len(why) > 0 {
			return fault.Invalid("", "%s", why[0])
		}
		slips := s.settle(tx, r)
		if len(slips) == 0 {
			return fault.Invalid("", "There is no unpaid milk in this period.")
		}
		dates := s.shiftDates(tx)
		for _, d := range s.deliveries.List(tx, func(d Delivery) bool {
			return d.Status == Accepted && d.RunID == 0 && !dates[d.ShiftID].Before(r.From) && !dates[d.ShiftID].After(r.To)
		}) {
			d.RunID = id
			if err := s.deliveries.Update(tx, &d); err != nil {
				return err
			}
		}
		net := 0.0
		for _, x := range slips {
			x.Status = SlipDue
			net = round2(net + x.Net)
			if err := s.slips.Insert(tx, &x); err != nil {
				return err
			}
			if err := s.applyItems(tx, x, 1); err != nil {
				return err
			}
		}
		r.Status, r.ApprovedBy, r.ApprovedAt = RunApproved, actor, time.Now().UTC()
		if err := s.runs.Update(tx, &r); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "approved", "run", id, fmt.Sprintf("net %.2f, farmers: %d", net, len(slips)))
	})
}

func (s *Service) applyItems(tx *store.Tx, x Slip, sign float64) error {
	for _, i := range x.Items {
		c, err := s.charges.Get(tx, i.ChargeID)
		if err != nil {
			return err
		}
		amount := i.Amount
		if amount < 0 {
			amount = -amount
		}
		c.Settled = round2(c.Settled + sign*amount)
		if err := s.charges.Update(tx, &c); err != nil {
			return err
		}
	}
	return nil
}

// WithdrawRun takes an approval back while nobody has been paid.
func (s *Service) WithdrawRun(actor string, id int64, reason string) error {
	return s.db.Update(func(tx *store.Tx) error {
		r, err := s.runs.Get(tx, id)
		if err != nil {
			return err
		}
		if r.Status != RunApproved {
			return fault.Invalid("", "%s is still a draft.", r.Number())
		}
		slips := s.slips.List(tx, func(x Slip) bool { return x.RunID == id })
		for _, x := range slips {
			if x.Status == SlipPaid {
				return fault.Invalid("", "Farmers have already been paid from %s.", r.Number())
			}
		}
		for _, x := range slips {
			if err := s.applyItems(tx, x, -1); err != nil {
				return err
			}
			if err := s.slips.Delete(tx, x.ID); err != nil {
				return err
			}
		}
		for _, d := range s.deliveries.List(tx, func(d Delivery) bool { return d.RunID == id }) {
			d.RunID = 0
			if err := s.deliveries.Update(tx, &d); err != nil {
				return err
			}
		}
		r.Status, r.ApprovedBy, r.ApprovedAt = RunDraft, "", time.Time{}
		if err := s.runs.Update(tx, &r); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "approval withdrawn", "run", id, reason)
	})
}

// PaySlips records payments of a run that were made outside the application.
func (s *Service) PaySlips(actor string, runID int64, slipIDs []int64, date time.Time, ref string) (int, float64, error) {
	if len(slipIDs) == 0 {
		return 0, 0, fault.Invalid("", "Tick the farmers who were paid.")
	}
	if date.After(Today()) {
		return 0, 0, fault.Invalid("date", "The day of payment is in the future.")
	}
	total := 0.0
	err := s.db.Update(func(tx *store.Tx) error {
		total = 0
		for _, id := range slipIDs {
			x, err := s.slips.Get(tx, id)
			if err != nil {
				return err
			}
			if x.RunID != runID {
				return store.ErrNotFound
			}
			f, err := s.farmers.Get(tx, x.FarmerID)
			if err != nil {
				return err
			}
			if x.Status != SlipDue {
				return fault.Invalid("", "The slip of %s is not open for payment.", f.Name)
			}
			x.Status, x.Method, x.PaidAt, x.PaidRef, x.PaidBy = SlipPaid, f.Method, date, ref, actor
			if err := s.slips.Update(tx, &x); err != nil {
				return err
			}
			if err := s.audit.Add(tx, actor, "paid", "slip", id, fmt.Sprintf("%.2f by %s %s", x.Net, x.Method, ref)); err != nil {
				return err
			}
			total = round2(total + x.Net)
		}
		return s.audit.Add(tx, actor, "paid", "run", runID, fmt.Sprintf("%.2f, farmers: %d, %s", total, len(slipIDs), ref))
	})
	return len(slipIDs), total, err
}

// HoldSlip stops a payment, or releases it when reason is empty.
func (s *Service) HoldSlip(actor string, id int64, reason string) error {
	return s.db.Update(func(tx *store.Tx) error {
		x, err := s.slips.Get(tx, id)
		if err != nil {
			return err
		}
		action := "put on hold"
		switch {
		case x.Status == SlipDue && reason != "":
			x.Status, x.HoldReason = SlipHeld, reason
		case x.Status == SlipDue:
			return fault.Invalid("reason", "Give a reason for the hold.")
		case x.Status == SlipHeld:
			action, x.Status, x.HoldReason = "released", SlipDue, ""
		default:
			return fault.Invalid("", "This slip is already paid.")
		}
		if err := s.slips.Update(tx, &x); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, action, "slip", id, reason)
	})
}

// SlipView is a payment slip with the milk it pays.
type SlipView struct {
	SlipRow
	Lines   []DeliveryRow // oldest first
	Top     string
	History []audit.Entry
}

// SlipByID returns one slip.
func (s *Service) SlipByID(id int64) (SlipView, error) {
	var v SlipView
	err := s.db.View(func(tx *store.Tx) error {
		rows := s.slipRows(tx, func(x Slip) bool { return x.ID == id })
		if len(rows) == 0 {
			return store.ErrNotFound
		}
		v.SlipRow, v.Top = rows[0], s.config(tx).ReceiptTop
		v.Lines = s.deliveryRows(tx, func(d Delivery) bool { return d.RunID == v.RunID && d.FarmerID == v.FarmerID })
		slices.SortStableFunc(v.Lines, func(a, b DeliveryRow) int {
			return cmp.Or(a.Shift.Date.Compare(b.Shift.Date), cmp.Compare(a.Shift.Session, b.Shift.Session), cmp.Compare(a.ID, b.ID))
		})
		v.History = s.audit.For(tx, "slip", id)
		return nil
	})
	return v, err
}
