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

func (s *Service) config(tx *store.Tx) Settings {
	if x, ok := s.settings.First(tx, func(Settings) bool { return true }); ok {
		return x
	}
	return Settings{
		CLRFactor: 0.25, FatFactor: 0.21, Constant: 0.36, Density: 1.03, MaxTemp: 0, MaxDeduct: 50,
		Deviation: 30, LossLimit: 0.5, WaitLimit: 24, ClerkDays: 1,
	}
}

// Config returns the settings, or the defaults when none are saved.
func (s *Service) Config() (Settings, error) {
	var x Settings
	err := s.db.View(func(tx *store.Tx) error { x = s.config(tx); return nil })
	return x, err
}

// SaveConfig changes the settings. Deliveries already entered stay as they are.
func (s *Service) SaveConfig(actor string, in Settings) error {
	return s.db.Update(func(tx *store.Tx) error {
		in.Meta = s.config(tx).Meta
		return save(s, tx, s.settings, &in, actor, "settings", fmt.Sprintf("SNF = %g x CLR + %g x fat + %g, density %g, deductions up to %g %%",
			in.CLRFactor, in.FatFactor, in.Constant, in.Density, in.MaxDeduct))
	})
}

// Centres lists collection centres by name.
func (s *Service) Centres(activeOnly bool) ([]Centre, error) {
	var out []Centre
	err := s.db.View(func(tx *store.Tx) error {
		out = s.centres.List(tx, func(x Centre) bool { return x.Active || !activeOnly })
		return nil
	})
	slices.SortStableFunc(out, func(a, b Centre) int { return cmp.Compare(a.Name, b.Name) })
	return out, err
}

// CentreByID returns one centre.
func (s *Service) CentreByID(id int64) (Centre, error) { return get(s, s.centres, id) }

// SaveCentre adds (id 0) or changes a centre.
func (s *Service) SaveCentre(actor string, id int64, in Centre) error {
	in.Code = code(in.Code)
	return s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.centres.First(tx, func(x Centre) bool { return x.Code == in.Code && x.ID != id }); dup {
			return fault.Invalid("code", "The code %s is already used.", in.Code)
		}
		if id != 0 {
			old, err := s.centres.Get(tx, id)
			if err != nil {
				return err
			}
			in.Meta = old.Meta
			if !in.Active {
				if n := s.farmers.Count(tx, func(f Farmer) bool { return f.Active && f.CentreID == id }); n > 0 {
					return fault.Invalid("active", "%d active farmers deliver here. Move them first.", n)
				}
				if s.shifts.Count(tx, func(x Shift) bool {
					return x.CentreID == id && x.LoadID == 0 && (x.Status == ShiftOpen || s.sum(tx, x.ID).Litres > 0)
				}) > 0 {
					return fault.Invalid("active", "There is still milk here, or a shift is open.")
				}
			}
		}
		return save(s, tx, s.centres, &in, actor, "centre", fmt.Sprintf("%s %s, %g litres, active %t", in.Code, in.Name, in.Capacity, in.Active))
	})
}

// FarmerRow is a farmer with the state of the account.
type FarmerRow struct {
	Farmer
	Centre Centre
	Unpaid float64 // milk not in a payment run yet
	Due    float64 // approved slips not paid
	Owes   float64 // remaining deductions less remaining bonuses
	Last   time.Time
}

// Balance is what the farmer would get if everything were settled today.
func (f FarmerRow) Balance() float64 { return round2(f.Unpaid + f.Due - f.Owes) }

func (s *Service) farmerRows(tx *store.Tx, keep func(Farmer) bool) []FarmerRow {
	centres, dates := index(tx, s.centres), s.shiftDates(tx)
	list := s.farmers.List(tx, keep)
	rows := make(map[int64]*FarmerRow, len(list))
	for _, f := range list {
		rows[f.ID] = &FarmerRow{Farmer: f, Centre: centres[f.CentreID]}
	}
	for _, d := range s.deliveries.List(tx, func(d Delivery) bool { return d.Status == Accepted }) {
		if r := rows[d.FarmerID]; r != nil {
			if d.RunID == 0 {
				r.Unpaid = round2(r.Unpaid + d.Amount)
			}
			if dates[d.ShiftID].After(r.Last) {
				r.Last = dates[d.ShiftID]
			}
		}
	}
	for _, c := range s.charges.List(tx, nil) {
		if r := rows[c.FarmerID]; r != nil {
			if c.Kind == ChargeBonus {
				r.Owes = round2(r.Owes - c.Remaining())
			} else {
				r.Owes = round2(r.Owes + c.Remaining())
			}
		}
	}
	for _, x := range s.slips.List(tx, func(x Slip) bool { return x.Status != SlipPaid }) {
		if r := rows[x.FarmerID]; r != nil {
			r.Due = round2(r.Due + x.Net)
		}
	}
	out := make([]FarmerRow, 0, len(list))
	for _, f := range list {
		out = append(out, *rows[f.ID])
	}
	slices.SortStableFunc(out, func(a, b FarmerRow) int { return cmp.Compare(a.Code, b.Code) })
	return out
}

// Farmers lists farmers by code. centreID 0 means all.
func (s *Service) Farmers(q string, centreID int64, activeOnly bool) ([]FarmerRow, error) {
	var out []FarmerRow
	err := s.db.View(func(tx *store.Tx) error {
		out = s.farmerRows(tx, func(f Farmer) bool {
			return (f.Active || !activeOnly) && (centreID == 0 || f.CentreID == centreID) && has(f.Code+" "+f.Name+" "+f.Phone, q)
		})
		return nil
	})
	return out, err
}

// FarmerView is the passbook of a farmer.
type FarmerView struct {
	FarmerRow
	Deliveries []DeliveryRow // newest first, within the period
	Charges    []Charge
	Slips      []SlipRow
	Total      Sum
	History    []audit.Entry
}

// FarmerByID returns a farmer with the deliveries of days in [from, to).
func (s *Service) FarmerByID(id int64, from, to time.Time) (FarmerView, error) {
	var v FarmerView
	err := s.db.View(func(tx *store.Tx) error {
		rows := s.farmerRows(tx, func(f Farmer) bool { return f.ID == id })
		if len(rows) == 0 {
			return store.ErrNotFound
		}
		v.FarmerRow = rows[0]
		dates := s.shiftDates(tx)
		v.Deliveries = s.deliveryRows(tx, func(d Delivery) bool { return d.FarmerID == id && within(dates[d.ShiftID], from, to) })
		for _, d := range v.Deliveries {
			v.Total.add(d.Delivery)
		}
		v.Charges = s.charges.List(tx, func(c Charge) bool { return c.FarmerID == id })
		slices.Reverse(v.Charges)
		v.Slips = s.slipRows(tx, func(x Slip) bool { return x.FarmerID == id })
		slices.Reverse(v.Slips)
		v.History = s.audit.For(tx, "farmer", id)
		return nil
	})
	return v, err
}

// SaveFarmer adds (id 0) or changes a farmer.
func (s *Service) SaveFarmer(actor string, id int64, in Farmer) (int64, error) {
	in.Code = code(in.Code)
	err := s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.farmers.First(tx, func(x Farmer) bool { return x.Code == in.Code && x.ID != id }); dup {
			return fault.Invalid("code", "The code %s is already used.", in.Code)
		}
		c, err := s.centres.Get(tx, in.CentreID)
		if err != nil {
			return err
		}
		if !c.Active {
			return fault.Invalid("centre_id", "%s is not in use.", c.Name)
		}
		if in.Method != "cash" && in.Account == "" {
			return fault.Invalid("account", "Enter the account or the mobile number for this way of payment.")
		}
		if id != 0 {
			rows := s.farmerRows(tx, func(f Farmer) bool { return f.ID == id })
			if len(rows) == 0 {
				return store.ErrNotFound
			}
			in.Meta = rows[0].Meta
			if rows[0].Active && !in.Active && (rows[0].Unpaid != 0 || rows[0].Due != 0 || rows[0].Owes != 0) {
				return fault.Invalid("active", "The account is not settled: milk %.2f, slips %.2f, deductions %.2f.", rows[0].Unpaid, rows[0].Due, rows[0].Owes)
			}
		}
		if err := save(s, tx, s.farmers, &in, actor, "farmer", fmt.Sprintf("%s, %s, paid by %s, active %t", in.Label(), c.Name, in.Method, in.Active)); err != nil {
			return err
		}
		id = in.ID
		return nil
	})
	return id, err
}

// AddCharge books an advance, a purchase or a bonus on a farmer's account.
func (s *Service) AddCharge(actor string, in Charge) error {
	return s.db.Update(func(tx *store.Tx) error {
		f, err := s.farmers.Get(tx, in.FarmerID)
		if err != nil {
			return err
		}
		if !f.Active {
			return fault.Invalid("", "%s is not in use.", f.Name)
		}
		if in.Date.After(Today()) {
			return fault.Invalid("date", "The day is in the future.")
		}
		if in.Instalment > in.Amount {
			return fault.Invalid("instalment", "The instalment is larger than the amount.")
		}
		if in.Kind == ChargeBonus {
			in.Instalment = 0
		}
		in.Amount, in.Instalment, in.By = round2(in.Amount), round2(in.Instalment), actor
		if err := s.charges.Insert(tx, &in); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "booked", "farmer", f.ID, fmt.Sprintf("%s %.2f, %s", in.KindText(), in.Amount, in.Note))
	})
}

// CancelCharge takes back an entry that no payment has touched.
func (s *Service) CancelCharge(actor string, farmerID, id int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		c, err := s.charges.Get(tx, id)
		if err != nil {
			return err
		}
		if c.FarmerID != farmerID {
			return store.ErrNotFound
		}
		if c.Cancelled {
			return fault.Invalid("", "This entry is already cancelled.")
		}
		if c.Settled != 0 {
			return fault.Invalid("", "%.2f of this entry is already in a payment. Book the opposite instead.", c.Settled)
		}
		c.Cancelled = true
		if err := s.charges.Update(tx, &c); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "entry cancelled", "farmer", farmerID, fmt.Sprintf("%s %.2f", c.KindText(), c.Amount))
	})
}
