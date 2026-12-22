package handlers

import (
	"time"

	"zenvosoft.com/dairy-collection-management-app/internal/domain"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/web"
)

func (s *server) loadList(c *web.Ctx) error {
	d, centre, from, to, err := filtered[domain.LoadRow](s, c)
	if err != nil {
		return err
	}
	rows, err := s.svc.Loads(centre, from, to)
	if err != nil {
		return err
	}
	d.Rows, d.Pager = web.Paginate(c, rows, 40)
	return c.Render("loads", "Tanker loads", d)
}

type waitingShift struct {
	domain.ShiftRow
	Field   string
	Checked bool
}

type loadFormPage struct {
	F      *web.Form
	Shifts []waitingShift
}

func (s *server) loadPage(f *web.Form, centre int64) (loadFormPage, error) {
	rows, err := s.svc.Waiting(centre)
	d := loadFormPage{F: f}
	for _, r := range rows {
		field := path("s_%d", r.ID)
		d.Shifts = append(d.Shifts, waitingShift{r, field, f.Bool(field)})
	}
	return d, err
}

func (s *server) loadNew(c *web.Ctx) error {
	d, err := s.loadPage(web.NewForm(map[string]string{"left_at": web.FormatDateTime(time.Now())}), queryID(c, "centre"))
	if err != nil {
		return err
	}
	return c.Render("load_form", "Send a tanker", d)
}

func (s *server) loadCreate(c *web.Ctx) error {
	f := c.Form()
	in := domain.Load{
		Tanker: f.Text("tanker", "Tanker", 40, true),
		Driver: f.Text("driver", "Driver", 60, false),
		Seal:   f.Text("seal", "Seal", 40, false),
		LeftAt: f.DateTime("left_at", "Departure", true),
		Dip:    f.Float("dip", "Measured litres", 0.01, 1_000_000, true),
		Temp:   f.Float("temp", "Temperature", 0, 60, false),
	}
	if f.OK() {
		id, err := s.svc.SendLoad(c.Actor(), in, ticked(f, "s_"))
		if err == nil {
			return c.Redirect(path("/loads/%d", id), "ok", "The tanker is on the road.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	d, err := s.loadPage(f, 0)
	if err != nil {
		return err
	}
	return c.RenderInvalid("load_form", "Send a tanker", d)
}

type loadData struct {
	domain.LoadView
	F *web.Form
}

func (s *server) loadView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.LoadByID(id)
	if err != nil {
		return err
	}
	return c.Render("load", v.Number(), loadData{v, web.NewForm(map[string]string{"arrived_at": web.FormatDateTime(time.Now())})})
}

func (s *server) loadReceive(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	in := domain.Load{
		ArrivedAt: f.DateTime("arrived_at", "Arrival", true),
		Litres:    f.Float("litres", "Litres", 0, 1_000_000, false),
		Fat:       f.Float("fat", "Fat", 0, 15, false),
		SNF:       f.Float("snf", "SNF", 0, 14, false),
		Slip:      f.Text("slip", "Weighing slip", 60, false),
		Note:      f.Text("note", "Note", 300, false),
	}
	if f.OK() {
		err := s.svc.ReceiveLoad(c.Actor(), id, in, f.Bool("refused"))
		if err == nil {
			return c.Redirect(path("/loads/%d", id), "ok", "Figures of the dairy saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	v, err := s.svc.LoadByID(id)
	if err != nil {
		return err
	}
	return c.RenderInvalid("load", v.Number(), loadData{v, f})
}

func (s *server) loadRecall(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	if err := s.svc.RecallLoad(c.Actor(), id); err != nil {
		return err
	}
	return c.Redirect("/loads", "ok", "Load removed. Its shifts wait for a tanker again.")
}
