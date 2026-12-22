// Package domain holds the rules of village and bulk milk collection: shifts,
// farmers' deliveries priced by fat and solids, tanker loads and the payment
// of farmers. It knows nothing about HTTP.
package domain

import (
	"fmt"
	"time"

	"zenvosoft.com/dairy-collection-management-app/internal/platform/audit"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/store"
)

// Sessions of a day.
const (
	Morning = "am"
	Evening = "pm"
)

// Milk types. Each has its own price charts.
const (
	Cow     = "cow"
	Buffalo = "buffalo"
	Goat    = "goat"
	Mixed   = "mixed"
)

// Delivery states.
const (
	Accepted = "accepted"
	Rejected = "rejected" // turned away, not in the tank and not paid
	Void     = "void"     // entered by mistake
)

// Chart kinds and states.
const (
	ByFormula = "formula"
	ByTable   = "table"

	ChartDraft    = "draft"
	ChartApproved = "approved"
	ChartRetired  = "retired"

	PerLitre = "litre"
	PerKg    = "kg"
)

// Shift states.
const (
	ShiftOpen   = "open"
	ShiftClosed = "closed"
)

// Tanker load states.
const (
	LoadOnRoad   = "road"
	LoadReceived = "received"
	LoadRefused  = "refused" // the dairy did not take it
)

// Kinds of entries on a farmer's account.
const (
	ChargeAdvance = "advance"
	ChargeFeed    = "feed"
	ChargeVet     = "vet"
	ChargeOther   = "other"
	ChargeBonus   = "bonus" // in favour of the farmer
)

// Payment states.
const (
	RunDraft    = "draft"
	RunApproved = "approved"

	SlipDue  = "due"
	SlipPaid = "paid"
	SlipHeld = "held"
)

// Settings hold the figures that differ between regions and dairies.
type Settings struct {
	store.Meta
	CLRFactor  float64 `json:"clr_factor"` // SNF = CLR x this + fat x FatFactor + Constant
	FatFactor  float64 `json:"fat_factor"`
	Constant   float64 `json:"constant"`
	Density    float64 `json:"density"`     // kg per litre when no lactometer reading is given
	MaxTemp    float64 `json:"max_temp"`    // warmer milk is marked, 0 = not checked
	MaxDeduct  float64 `json:"max_deduct"`  // percent of the milk money that deductions may take
	Deviation  float64 `json:"deviation"`   // percent from the farmer's average that is marked
	LossLimit  float64 `json:"loss_limit"`  // percent of litres lost between centre and dairy
	WaitLimit  int64   `json:"wait_limit"`  // hours milk may wait for the tanker
	ClerkDays  int64   `json:"clerk_days"`  // how many days back a clerk may open a shift
	ReceiptTop string  `json:"receipt_top"` // printed above a receipt
}

// SNF works out solids-not-fat from the corrected lactometer reading.
func (x Settings) SNF(clr, fat float64) float64 {
	return round2(clr*x.CLRFactor + fat*x.FatFactor + x.Constant)
}

// Centre is a place where farmers bring milk.
type Centre struct {
	store.Meta
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Capacity float64 `json:"capacity"` // litres of the tank or of all cans
	Active   bool    `json:"active"`
}

// Farmer is a supplier of milk.
type Farmer struct {
	store.Meta
	Code     string `json:"code"`
	Name     string `json:"name"`
	CentreID int64  `json:"centre_id"`
	Milk     string `json:"milk"` // what the farmer usually brings
	Phone    string `json:"phone"`
	Method   string `json:"method"` // cash, bank, mobile
	Account  string `json:"account"`
	Active   bool   `json:"active"`
}

// Label is code and name.
func (f Farmer) Label() string { return f.Code + " " + f.Name }

// Chart is the price of one milk type from a day on.
type Chart struct {
	store.Meta
	Name     string      `json:"name"`
	Milk     string      `json:"milk"`
	Kind     string      `json:"kind"`
	Unit     string      `json:"unit"` // price per litre or per kg of milk
	From     time.Time   `json:"from"`
	FatPrice float64     `json:"fat_price"` // formula: price of 1 % fat in one unit of milk
	SNFPrice float64     `json:"snf_price"`
	Base     float64     `json:"base"`
	MinFat   float64     `json:"min_fat"`
	MinSNF   float64     `json:"min_snf"`
	Fats     []float64   `json:"fats"` // table: row heads, rising
	SNFs     []float64   `json:"snfs"` // table: column heads, rising
	Rates    [][]float64 `json:"rates"`
	Status   string      `json:"status"`
}

// Shift is one collection session at a centre.
type Shift struct {
	store.Meta
	CentreID int64     `json:"centre_id"`
	Date     time.Time `json:"date"`
	Session  string    `json:"session"`
	Status   string    `json:"status"`
	OpenedBy string    `json:"opened_by"`
	ClosedBy string    `json:"closed_by"`
	ClosedAt time.Time `json:"closed_at"`
	Dip      float64   `json:"dip"` // litres measured in the tank for this shift
	Note     string    `json:"note"`
	LoadID   int64     `json:"load_id"`
}

// SessionText is the session in words.
func (s Shift) SessionText() string { return sessionText(s.Session) }

func sessionText(v string) string {
	if v == Evening {
		return "Evening"
	}
	return "Morning"
}

// Title names the shift by day and session.
func (s Shift) Title() string {
	return s.Date.Local().Format("Mon 2 Jan 2006") + ", " + s.SessionText()
}

// Delivery is the milk one farmer brought to a shift.
type Delivery struct {
	store.Meta
	ShiftID  int64   `json:"shift_id"`
	FarmerID int64   `json:"farmer_id"`
	Milk     string  `json:"milk"`
	Litres   float64 `json:"litres"`
	Kg       float64 `json:"kg"`
	Fat      float64 `json:"fat"`
	SNF      float64 `json:"snf"`
	CLR      float64 `json:"clr"`
	Temp     float64 `json:"temp"`
	ChartID  int64   `json:"chart_id"`
	Rate     float64 `json:"rate"`
	Amount   float64 `json:"amount"`
	Status   string  `json:"status"`
	Reason   string  `json:"reason"`
	Flag     string  `json:"flag"` // what looked unusual
	Ref      string  `json:"ref"`
	RunID    int64   `json:"run_id"` // payment run that paid it
	By       string  `json:"by"`
}

// Number is the printed receipt number.
func (d Delivery) Number() string { return fmt.Sprintf("M-%06d", d.ID) }

// FatKg is the weight of fat: kg x fat / 100.
func (d Delivery) FatKg() float64 { return d.Kg * d.Fat / 100 }

// SNFKg is the weight of solids-not-fat.
func (d Delivery) SNFKg() float64 { return d.Kg * d.SNF / 100 }

// StatusText is the state in words.
func (d Delivery) StatusText() string {
	switch d.Status {
	case Accepted:
		if d.RunID != 0 {
			return "Settled"
		}
		return "Accepted"
	case Rejected:
		return "Rejected"
	}
	return "Void"
}

// StatusKind is the badge colour.
func (d Delivery) StatusKind() string {
	switch d.Status {
	case Accepted:
		return "good"
	case Rejected:
		return "bad"
	}
	return "muted"
}

// Load is one tanker trip with the milk of one or more shifts.
type Load struct {
	store.Meta
	CentreID int64     `json:"centre_id"`
	Tanker   string    `json:"tanker"`
	Driver   string    `json:"driver"`
	Seal     string    `json:"seal"`
	LeftAt   time.Time `json:"left_at"`
	Dip      float64   `json:"dip"`  // litres measured when loading
	Temp     float64   `json:"temp"` // at loading
	Status   string    `json:"status"`
	// The dairy's own weighing and analysis.
	ArrivedAt time.Time `json:"arrived_at"`
	Litres    float64   `json:"litres"`
	Fat       float64   `json:"fat"`
	SNF       float64   `json:"snf"`
	Slip      string    `json:"slip"`
	Note      string    `json:"note"`
}

// Number is the printed load number.
func (l Load) Number() string { return fmt.Sprintf("T-%05d", l.ID) }

// StatusText is the state in words.
func (l Load) StatusText() string {
	switch l.Status {
	case LoadOnRoad:
		return "On the road"
	case LoadReceived:
		return "Received"
	}
	return "Refused by the dairy"
}

// StatusKind is the badge colour.
func (l Load) StatusKind() string {
	switch l.Status {
	case LoadOnRoad:
		return "info"
	case LoadReceived:
		return "good"
	}
	return "bad"
}

// Charge is money the farmer owes, or a bonus the farmer gets.
type Charge struct {
	store.Meta
	FarmerID   int64     `json:"farmer_id"`
	Date       time.Time `json:"date"`
	Kind       string    `json:"kind"`
	Amount     float64   `json:"amount"`
	Instalment float64   `json:"instalment"` // most to take in one payment, 0 = all
	Settled    float64   `json:"settled"`
	Note       string    `json:"note"`
	By         string    `json:"by"`
	Cancelled  bool      `json:"cancelled"`
}

// Remaining is what has not been settled yet.
func (c Charge) Remaining() float64 {
	if c.Cancelled {
		return 0
	}
	return round2(c.Amount - c.Settled)
}

// KindText is the kind in words.
func (c Charge) KindText() string { return chargeText(c.Kind) }

func chargeText(kind string) string {
	switch kind {
	case ChargeAdvance:
		return "Advance"
	case ChargeFeed:
		return "Feed"
	case ChargeVet:
		return "Veterinary"
	case ChargeBonus:
		return "Bonus"
	}
	return "Other deduction"
}

// Run is the payment of all farmers for a period.
type Run struct {
	store.Meta
	From       time.Time `json:"from"`
	To         time.Time `json:"to"` // inclusive
	Status     string    `json:"status"`
	Note       string    `json:"note"`
	ApprovedBy string    `json:"approved_by"`
	ApprovedAt time.Time `json:"approved_at"`
}

// Number is the printed run number.
func (r Run) Number() string { return fmt.Sprintf("P-%04d", r.ID) }

// SlipItem is one deduction or bonus on a payment slip.
type SlipItem struct {
	ChargeID int64   `json:"charge_id"`
	Kind     string  `json:"kind"`
	Note     string  `json:"note"`
	Amount   float64 `json:"amount"` // positive for a bonus, negative for a deduction
	Left     float64 `json:"left"`   // still owed afterwards
}

// KindText is the kind in words.
func (i SlipItem) KindText() string { return chargeText(i.Kind) }

// Slip is the payment of one farmer in a run.
type Slip struct {
	store.Meta
	RunID      int64      `json:"run_id"`
	FarmerID   int64      `json:"farmer_id"`
	Deliveries int        `json:"deliveries"`
	Litres     float64    `json:"litres"`
	Kg         float64    `json:"kg"`
	FatKg      float64    `json:"fat_kg"`
	SNFKg      float64    `json:"snf_kg"`
	Milk       float64    `json:"milk"` // money for milk
	Bonus      float64    `json:"bonus"`
	Deducted   float64    `json:"deducted"`
	Net        float64    `json:"net"`
	Items      []SlipItem `json:"items"`
	Status     string     `json:"status"`
	Method     string     `json:"method"`
	PaidAt     time.Time  `json:"paid_at"`
	PaidRef    string     `json:"paid_ref"`
	PaidBy     string     `json:"paid_by"`
	HoldReason string     `json:"hold_reason"`
}

// AvgFat is the weighted fat percentage: fat kg / milk kg x 100.
func (s Slip) AvgFat() float64 { return 100 * ratio(s.FatKg, s.Kg) }

// AvgSNF is the weighted solids-not-fat percentage.
func (s Slip) AvgSNF() float64 { return 100 * ratio(s.SNFKg, s.Kg) }

// StatusText is the state in words.
func (s Slip) StatusText() string {
	switch s.Status {
	case SlipDue:
		return "To pay"
	case SlipPaid:
		return "Paid"
	case SlipHeld:
		return "On hold"
	}
	return "Preview"
}

// StatusKind is the badge colour.
func (s Slip) StatusKind() string {
	switch s.Status {
	case SlipDue:
		return "warn"
	case SlipPaid:
		return "good"
	case SlipHeld:
		return "bad"
	}
	return "info"
}

// Service holds the tables and applies the rules.
type Service struct {
	db    *store.DB
	audit *audit.Log

	settings   *store.Table[Settings, *Settings]
	centres    *store.Table[Centre, *Centre]
	farmers    *store.Table[Farmer, *Farmer]
	charts     *store.Table[Chart, *Chart]
	shifts     *store.Table[Shift, *Shift]
	deliveries *store.Table[Delivery, *Delivery]
	loads      *store.Table[Load, *Load]
	charges    *store.Table[Charge, *Charge]
	runs       *store.Table[Run, *Run]
	slips      *store.Table[Slip, *Slip]
}

// New registers the tables. Call it before the application runs.
func New(db *store.DB, log *audit.Log) *Service {
	return &Service{
		db: db, audit: log,
		settings:   store.NewTable[Settings](db, "settings"),
		centres:    store.NewTable[Centre](db, "centres"),
		farmers:    store.NewTable[Farmer](db, "farmers"),
		charts:     store.NewTable[Chart](db, "charts"),
		shifts:     store.NewTable[Shift](db, "shifts"),
		deliveries: store.NewTable[Delivery](db, "deliveries"),
		loads:      store.NewTable[Load](db, "loads"),
		charges:    store.NewTable[Charge](db, "charges"),
		runs:       store.NewTable[Run](db, "payment_runs"),
		slips:      store.NewTable[Slip](db, "payment_slips"),
	}
}
