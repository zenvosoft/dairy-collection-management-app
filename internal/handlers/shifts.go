package handlers

import (
	"fmt"
	"strconv"
	"time"

	"zenvosoft.com/dairy-collection-management-app/internal/domain"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/auth"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/web"
)

var sessions = []web.Option{{Value: domain.Morning, Label: "Morning"}, {Value: domain.Evening, Label: "Evening"}}

// queryID reads a record ID from the address, or 0.
func queryID(c *web.Ctx, name string) int64 {
	id, err := strconv.ParseInt(c.Query(name), 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// filterPage is a list with a centre and a period.
type filterPage[T any] struct {
	F       *web.Form
	Rows    []T
	Pager   web.Pager
	Centres []web.Option
	Export  string
}

// filtered builds the filter form of such a list.
func filtered[T any](s *server, c *web.Ctx) (d filterPage[T], centre int64, from, to time.Time, err error) {
	from, to = period(c)
	d.F = web.NewForm(map[string]string{"centre": c.Query("centre"), "from": web.FormatDate(from), "to": web.FormatDate(to)})
	d.Centres, err = s.centreOptions(c.Query("centre"))
	return d, queryID(c, "centre"), from, dayAfter(to), err
}

func (s *server) shiftList(c *web.Ctx) error {
	d, centre, from, to, err := filtered[domain.ShiftRow](s, c)
	if err != nil {
		return err
	}
	rows, err := s.svc.Shifts(centre, from, to)
	if err != nil {
		return err
	}
	d.Rows, d.Pager = web.Paginate(c, rows, 40)
	return c.Render("shifts", "Shifts", d)
}

func (s *server) shiftPage(f *web.Form) (recordForm, error) {
	centres, err := s.centreOptions("")
	return recordForm{F: f, Title: "Open a shift", Action: "/shifts/new", Back: "/shifts", New: true, Choices: map[string][]web.Option{"centre": centres, "session": sessions}}, err
}

func (s *server) shiftNew(c *web.Ctx) error {
	session := domain.Morning
	if time.Now().Hour() >= 13 {
		session = domain.Evening
	}
	d, err := s.shiftPage(web.NewForm(map[string]string{"date": web.FormatDate(domain.Today()), "session": session, "centre_id": c.Query("centre")}))
	if err != nil {
		return err
	}
	return c.Render("shift_form", d.Title, d)
}

func (s *server) shiftCreate(c *web.Ctx) error {
	f := c.Form()
	centre := f.ID("centre_id", "Centre", true)
	date := f.Date("date", "Day", true)
	session := f.Choice("session", "Session", sessions, true)
	if f.OK() {
		id, err := s.svc.OpenShift(c.Actor(), centre, date, session, c.User.Can(auth.Supervisor))
		if err == nil {
			return c.Redirect(path("/shifts/%d", id), "ok", "Shift opened.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	d, err := s.shiftPage(f)
	if err != nil {
		return err
	}
	return c.RenderInvalid("shift_form", d.Title, d)
}

type shiftData struct {
	domain.ShiftView
	F     *web.Form
	Milks []web.Option
	Shown []domain.DeliveryRow
	Pager web.Pager
}

// shiftData loads the shift with the entry form f.
func (s *server) shiftData(c *web.Ctx, id int64, f *web.Form) (shiftData, error) {
	v, err := s.svc.ShiftByID(id)
	d := shiftData{ShiftView: v, F: f, Milks: milkTypes}
	d.Shown, d.Pager = web.Paginate(c, v.Deliveries, 60)
	return d, err
}

func (s *server) shiftView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	d, err := s.shiftData(c, id, web.NewForm(nil))
	if err != nil {
		return err
	}
	return c.Render("shift", d.Centre.Name+", "+d.Title(), d)
}

func (s *server) shiftExport(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.ShiftByID(id)
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(v.Deliveries))
	for _, d := range v.Deliveries {
		out = append(out, []string{
			d.Number(), v.Centre.Code, web.FormatDate(v.Date), v.Session, d.Farmer.Code, d.Farmer.Name, d.Milk, d.StatusText(),
			fixed(d.Litres, 2), fixed(d.Kg, 2), fixed(d.Fat, 2), fixed(d.SNF, 2), web.FormatFloat(d.CLR), web.FormatFloat(d.Temp), fixed(d.Rate, 2), fixed(d.Amount, 2), d.Reason, d.Flag, d.Ref,
		})
	}
	return c.CSV(fmt.Sprintf("shift-%d.csv", id), []string{
		"receipt", "centre", "date", "session", "farmer", "name", "milk", "status", "litres", "kg", "fat", "snf", "clr", "temp", "rate", "amount", "reason", "remark", "reference",
	}, out)
}

func deliveryInput(f *web.Form) domain.DeliveryInput {
	return domain.DeliveryInput{
		Milk:   f.Choice("milk", "Milk", milkTypes, false),
		Litres: f.Float("litres", "Litres", 0.01, 100_000, true),
		Fat:    f.Float("fat", "Fat", 0, 15, false),
		SNF:    f.Float("snf", "SNF", 0, 14, false),
		CLR:    f.Float("clr", "Lactometer reading", 0, 45, false),
		Temp:   f.Float("temp", "Temperature", 0, 60, false),
		Reject: f.Text("reject", "Reason for the rejection", 120, false),
	}
}

func (s *server) deliveryCreate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	in := deliveryInput(f)
	in.Farmer, in.Second = f.Text("farmer", "Farmer", 20, true), f.Bool("second")
	if f.OK() {
		d, _, err := s.svc.AddDelivery(c.Actor(), id, in)
		if err == nil {
			text := fmt.Sprintf("%s: %s litres at %.2f = %.2f.", d.Number(), web.FormatFloat(d.Litres), d.Rate, d.Amount)
			if d.Status == domain.Rejected {
				text = d.Number() + ": the milk was rejected."
			}
			if d.Flag != "" {
				text += " Look again: " + d.Flag + "."
			}
			return c.Redirect(path("/shifts/%d", id), "ok", text)
		}
		if !f.Absorb(err) {
			return err
		}
	}
	d, err := s.shiftData(c, id, f)
	if err != nil {
		return err
	}
	return c.RenderInvalid("shift", d.Centre.Name+", "+d.Title(), d)
}

func (s *server) importForm(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	d, err := s.shiftData(c, id, web.NewForm(nil))
	if err != nil {
		return err
	}
	return c.Render("shift_import", "Import milk", d)
}

func (s *server) importDeliveries(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	raw := []byte(f.Get("text"))
	if file, err := c.Upload("file"); err == nil && len(file) > 0 {
		raw = file
	}
	if len(raw) == 0 {
		f.Fail("file", "Choose a file or paste its lines.")
	} else {
		added, repeated, err := s.svc.ImportDeliveries(c.Actor(), id, raw)
		if err == nil {
			return c.Redirect(path("/shifts/%d", id), "ok", fmt.Sprintf("Deliveries imported: %d. Already known by their reference: %d.", added, repeated))
		}
		if !f.Absorb(err) {
			return err
		}
	}
	d, err := s.shiftData(c, id, f)
	if err != nil {
		return err
	}
	return c.RenderInvalid("shift_import", "Import milk", d)
}

func (s *server) shiftClose(c *web.Ctx) error {
	f := c.Form()
	dip := f.Float("dip", "Measured litres", 0, 1_000_000, true)
	note := f.Text("note", "Explanation", 200, false)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/shifts/%d", "Shift closed.", func(id int64) error { return s.svc.CloseShift(c.Actor(), id, dip, note) })
}

func (s *server) shiftReopen(c *web.Ctx) error {
	f := c.Form()
	reason := f.Text("reason", "Reason", 200, true)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/shifts/%d", "Shift opened again.", func(id int64) error { return s.svc.ReopenShift(c.Actor(), id, reason) })
}

func (s *server) deliveryView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	d, err := s.svc.DeliveryByID(id)
	if err != nil {
		return err
	}
	return c.Render("delivery", d.Number(), d)
}

type deliveryEditPage struct {
	domain.DeliveryView
	F     *web.Form
	Milks []web.Option
}

func (s *server) deliveryEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	d, err := s.svc.DeliveryByID(id)
	if err != nil {
		return err
	}
	values := map[string]string{
		"milk": d.Milk, "litres": web.FormatFloat(d.Litres), "fat": web.FormatFloat(d.Fat), "clr": web.FormatFloat(d.CLR),
		"temp": web.FormatFloat(d.Temp), "reject": d.Reason, "snf": web.FormatFloat(d.SNF),
	}
	if d.CLR > 0 {
		values["snf"] = "" // worked out again from the lactometer reading
	}
	return c.Render("delivery_form", "Correct "+d.Number(), deliveryEditPage{d, web.NewForm(values), milkTypes})
}

func (s *server) deliveryUpdate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	in := deliveryInput(f)
	why := f.Text("why", "Reason for the correction", 200, true)
	if f.OK() {
		err := s.svc.CorrectDelivery(c.Actor(), id, in, why, c.User.Can(auth.Supervisor))
		if err == nil {
			return c.Redirect(path("/deliveries/%d", id), "ok", "Entry corrected.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	d, err := s.svc.DeliveryByID(id)
	if err != nil {
		return err
	}
	return c.RenderInvalid("delivery_form", "Correct "+d.Number(), deliveryEditPage{d, f, milkTypes})
}

func (s *server) deliveryVoid(c *web.Ctx) error {
	f := c.Form()
	why := f.Text("why", "Reason", 200, true)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/deliveries/%d", "Entry is void.", func(id int64) error {
		return s.svc.VoidDelivery(c.Actor(), id, why, c.User.Can(auth.Supervisor))
	})
}
