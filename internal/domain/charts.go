package domain

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/dairy-collection-management-app/internal/platform/audit"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/fault"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/store"
)

// RateFor returns the price of one litre or kilogram.
//
// Formula: base + fat x price per fat point + SNF x price per SNF point.
// Table: the row of the highest fat step not above the reading, and the
// column of the highest SNF step not above the reading.
func (c Chart) RateFor(fat, snf float64) (float64, error) {
	if fat+1e-9 < c.MinFat || snf+1e-9 < c.MinSNF {
		return 0, fault.Invalid("", "Fat %g %% and SNF %g %% are below the minimum of the price chart (%g and %g). Reject the milk, or correct the reading.", fat, snf, c.MinFat, c.MinSNF)
	}
	if c.Kind == ByFormula {
		return round2(c.Base + fat*c.FatPrice + snf*c.SNFPrice), nil
	}
	return c.Rates[step(c.Fats, fat)][step(c.SNFs, snf)], nil
}

func step(steps []float64, v float64) int {
	n := 0
	for i, s := range steps {
		if s <= v+1e-9 {
			n = i
		}
	}
	return n
}

// KindText is the kind in words.
func (c Chart) KindText() string {
	if c.Kind == ByTable {
		return "Table"
	}
	return "Formula"
}

// Ready reports whether the chart has prices.
func (c Chart) Ready() bool {
	if c.Kind == ByTable {
		return len(c.Rates) > 0
	}
	return c.FatPrice > 0 || c.SNFPrice > 0 || c.Base > 0
}

// ChartRow is a chart with its place in time.
type ChartRow struct {
	Chart
	Current bool // used for milk of today
	Used    int  // deliveries priced with it
}

// StatusText is the state in words.
func (c ChartRow) StatusText() string {
	switch {
	case c.Status == ChartDraft:
		return "Draft"
	case c.Status == ChartRetired:
		return "Withdrawn"
	case c.Current:
		return "In use"
	case c.From.After(Today()):
		return "Starts later"
	}
	return "Replaced"
}

// StatusKind is the badge colour.
func (c ChartRow) StatusKind() string {
	switch c.StatusText() {
	case "Draft":
		return "warn"
	case "In use":
		return "good"
	case "Starts later":
		return "info"
	}
	return "muted"
}

// chartFor finds the approved chart of a milk type for a day: the one with the
// latest start that is not after the day.
func (s *Service) chartFor(tx *store.Tx, milk string, date time.Time) (Chart, bool) {
	var best Chart
	for _, c := range s.charts.List(tx, func(c Chart) bool { return c.Status == ChartApproved && c.Milk == milk && !c.From.After(date) }) {
		if best.ID == 0 || c.From.After(best.From) {
			best = c
		}
	}
	return best, best.ID != 0
}

func (s *Service) chartRows(tx *store.Tx, keep func(Chart) bool) []ChartRow {
	used := map[int64]int{}
	for _, d := range s.deliveries.List(tx, nil) {
		used[d.ChartID]++
	}
	var out []ChartRow
	for _, c := range s.charts.List(tx, keep) {
		now, ok := s.chartFor(tx, c.Milk, Today())
		out = append(out, ChartRow{Chart: c, Current: ok && now.ID == c.ID, Used: used[c.ID]})
	}
	slices.SortStableFunc(out, func(a, b ChartRow) int { return cmp.Or(cmp.Compare(a.Milk, b.Milk), b.From.Compare(a.From)) })
	return out
}

// Charts lists all price charts.
func (s *Service) Charts() ([]ChartRow, error) {
	var out []ChartRow
	err := s.db.View(func(tx *store.Tx) error { out = s.chartRows(tx, nil); return nil })
	return out, err
}

// ChartView is a chart with its history.
type ChartView struct {
	ChartRow
	History []audit.Entry
}

// ChartByID returns one chart.
func (s *Service) ChartByID(id int64) (ChartView, error) {
	var v ChartView
	err := s.db.View(func(tx *store.Tx) error {
		rows := s.chartRows(tx, func(c Chart) bool { return c.ID == id })
		if len(rows) == 0 {
			return store.ErrNotFound
		}
		v.ChartRow, v.History = rows[0], s.audit.For(tx, "chart", id)
		return nil
	})
	return v, err
}

func (s *Service) draftChart(tx *store.Tx, id int64) (Chart, error) {
	c, err := s.charts.Get(tx, id)
	if err == nil && c.Status != ChartDraft {
		err = fault.Invalid("", "This chart is approved and cannot change. Make a new one with a later start.")
	}
	return c, err
}

// SaveChart adds (id 0) or changes a draft chart.
func (s *Service) SaveChart(actor string, id int64, in Chart) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error {
		c := Chart{Status: ChartDraft}
		if id != 0 {
			var err error
			if c, err = s.draftChart(tx, id); err != nil {
				return err
			}
		}
		c.Name, c.Milk, c.Kind, c.Unit, c.From = in.Name, in.Milk, in.Kind, in.Unit, in.From
		c.FatPrice, c.SNFPrice, c.Base = in.FatPrice, in.SNFPrice, in.Base
		if in.Kind == ByTable {
			c.FatPrice, c.SNFPrice, c.Base = 0, 0, 0 // the minimum comes from the table
		} else {
			c.MinFat, c.MinSNF, c.Fats, c.SNFs, c.Rates = in.MinFat, in.MinSNF, nil, nil, nil
		}
		if err := save(s, tx, s.charts, &c, actor, "chart", fmt.Sprintf("%s, %s milk from %s", c.Name, c.Milk, day(c.From))); err != nil {
			return err
		}
		id = c.ID
		return nil
	})
	return id, err
}

// csvRows reads a comma or semicolon separated file.
func csvRows(raw []byte) ([][]string, error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	raw = bytes.ReplaceAll(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), []byte("\r"), []byte("\n"))
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord, r.TrimLeadingSpace = -1, true
	if head, _, _ := bytes.Cut(raw, []byte("\n")); bytes.Count(head, []byte(";")) > bytes.Count(head, []byte(",")) {
		r.Comma = ';'
	}
	var out [][]string
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fault.Invalid("file", "The file cannot be read: %v", err)
		}
		for i := range row {
			row[i] = strings.TrimSpace(row[i])
		}
		out = append(out, row)
	}
	if len(out) < 2 {
		return nil, fault.Invalid("file", "The file needs a heading and at least one line below it.")
	}
	return out, nil
}

// LoadTable fills a draft chart of kind table. The first line holds the SNF
// steps after an empty or named cell, every other line a fat step and its
// prices.
func (s *Service) LoadTable(actor string, id int64, raw []byte) error {
	rows, err := csvRows(raw)
	if err != nil {
		return err
	}
	steps := func(name string, before, v float64) error {
		if v < 0 || v > 20 {
			return fault.Invalid("file", "%s %g is not a percentage of milk.", name, v)
		}
		if v <= before {
			return fault.Invalid("file", "The %s steps must rise, but %g follows %g.", name, v, before)
		}
		return nil
	}
	number := func(line, col int, text string) (float64, error) {
		v, err := strconv.ParseFloat(text, 64)
		if err != nil || v < 0 || v > 1_000_000 {
			return 0, fault.Invalid("file", "Line %d, column %d: %q is not a valid number.", line, col, text)
		}
		return v, nil
	}
	var fats, snfs []float64
	var rates [][]float64
	last := -1.0
	for i, text := range rows[0][1:] {
		v, err := number(1, i+2, text)
		if err != nil {
			return err
		}
		if err := steps("SNF", last, v); err != nil {
			return err
		}
		snfs, last = append(snfs, v), v
	}
	if len(snfs) == 0 || len(snfs) > 100 || len(rows) > 201 {
		return fault.Invalid("file", "The table needs 1 to 100 SNF columns and 1 to 200 fat lines.")
	}
	last = -1
	for n, row := range rows[1:] {
		if len(row) != len(snfs)+1 {
			return fault.Invalid("file", "Line %d has %d prices, but there are %d SNF steps.", n+2, len(row)-1, len(snfs))
		}
		v, err := number(n+2, 1, row[0])
		if err != nil {
			return err
		}
		if err := steps("fat", last, v); err != nil {
			return err
		}
		fats, last = append(fats, v), v
		line := make([]float64, len(snfs))
		for i, text := range row[1:] {
			if line[i], err = number(n+2, i+2, text); err != nil {
				return err
			}
			line[i] = round2(line[i])
		}
		rates = append(rates, line)
	}
	return s.db.Update(func(tx *store.Tx) error {
		c, err := s.draftChart(tx, id)
		if err != nil {
			return err
		}
		if c.Kind != ByTable {
			return fault.Invalid("", "This chart is worked out by a formula.")
		}
		c.Fats, c.SNFs, c.Rates, c.MinFat, c.MinSNF = fats, snfs, rates, fats[0], snfs[0]
		if err := s.charts.Update(tx, &c); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "table loaded", "chart", id, fmt.Sprintf("%d fat steps, %d SNF steps", len(fats), len(snfs)))
	})
}

// ApproveChart puts a chart into force. It cannot start on a day for which
// milk of its type has already been priced.
func (s *Service) ApproveChart(actor string, id int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		c, err := s.draftChart(tx, id)
		if err != nil {
			return err
		}
		if !c.Ready() {
			return fault.Invalid("", "Enter the prices first.")
		}
		if other, dup := s.charts.First(tx, func(x Chart) bool { return x.Status == ChartApproved && x.Milk == c.Milk && x.From.Equal(c.From) }); dup {
			return fault.Invalid("", "%s starts on the same day for the same milk.", other.Name)
		}
		dates := s.shiftDates(tx)
		if d, found := s.deliveries.First(tx, func(d Delivery) bool {
			return d.Status == Accepted && d.Milk == c.Milk && !dates[d.ShiftID].Before(c.From)
		}); found {
			return fault.Invalid("", "Milk of %s is already priced (%s). Choose a later start.", day(dates[d.ShiftID]), d.Number())
		}
		c.Status = ChartApproved
		if err := s.charts.Update(tx, &c); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "approved", "chart", id, "from "+day(c.From))
	})
}

// WithdrawChart drops a draft, or an approved chart that no milk was priced with.
func (s *Service) WithdrawChart(actor string, id int64, reason string) error {
	return s.db.Update(func(tx *store.Tx) error {
		c, err := s.charts.Get(tx, id)
		if err != nil {
			return err
		}
		if c.Status == ChartRetired {
			return fault.Invalid("", "The chart is already withdrawn.")
		}
		if n := s.deliveries.Count(tx, func(d Delivery) bool { return d.ChartID == id }); n > 0 {
			return fault.Invalid("", "%d deliveries are priced with this chart. Replace it with a newer one.", n)
		}
		c.Status = ChartRetired
		if err := s.charts.Update(tx, &c); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "withdrawn", "chart", id, reason)
	})
}

func (s *Service) shiftDates(tx *store.Tx) map[int64]time.Time {
	out := map[int64]time.Time{}
	for _, x := range s.shifts.List(tx, nil) {
		out[x.ID] = x.Date
	}
	return out
}
