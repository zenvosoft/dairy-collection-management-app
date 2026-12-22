package handlers

import (
	"fmt"

	"zenvosoft.com/dairy-collection-management-app/internal/domain"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/web"
)

func (s *server) runList(c *web.Ctx) error {
	rows, err := s.svc.Runs()
	if err != nil {
		return err
	}
	d := filterPage[domain.RunRow]{}
	d.Rows, d.Pager = web.Paginate(c, rows, 25)
	return c.Render("payments", "Payments", d)
}

func (s *server) runNew(c *web.Ctx) error {
	from, to, err := s.svc.NextPeriod()
	if err != nil {
		return err
	}
	return c.Render("payment_form", "New payment", web.NewForm(map[string]string{"from": web.FormatDate(from), "to": web.FormatDate(to)}))
}

func (s *server) runCreate(c *web.Ctx) error {
	f := c.Form()
	from, to := f.Date("from", "First day", true), f.Date("to", "Last day", true)
	note := f.Text("note", "Note", 200, false)
	if f.OK() {
		id, err := s.svc.CreateRun(c.Actor(), from, to, note)
		if err == nil {
			return c.Redirect(path("/payments/%d", id), "ok", "Draft created. Check it before you approve it.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("payment_form", "New payment", f)
}

type runData struct {
	domain.RunView
	Today string
}

func (s *server) runView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.RunByID(id)
	if err != nil {
		return err
	}
	return c.Render("payment", v.Number(), runData{v, web.FormatDate(domain.Today())})
}

func (s *server) runExport(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.RunByID(id)
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(v.Slips))
	for _, x := range v.Slips {
		out = append(out, []string{
			v.Number(), web.FormatDate(v.From), web.FormatDate(v.To), x.Farmer.Code, x.Farmer.Name, x.Farmer.Method, x.Farmer.Account,
			fixed(x.Litres, 2), fixed(x.AvgFat(), 2), fixed(x.AvgSNF(), 2), fixed(x.Milk, 2), fixed(x.Bonus, 2), fixed(x.Deducted, 2), fixed(x.Net, 2), x.StatusText(), x.PaidRef,
		})
	}
	return c.CSV(v.Number()+".csv", []string{
		"payment", "from", "to", "farmer", "name", "paid_by", "account", "litres", "fat", "snf", "milk", "bonus", "deductions", "net", "status", "payment_reference",
	}, out)
}

func (s *server) runApprove(c *web.Ctx) error {
	return act(c, "/payments/%d", "Payment approved. The slips can be printed and paid.", func(id int64) error { return s.svc.ApproveRun(c.Actor(), id) })
}

func (s *server) runWithdraw(c *web.Ctx) error {
	f := c.Form()
	reason := f.Text("reason", "Reason", 200, true)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/payments/%d", "The payment is a draft again.", func(id int64) error { return s.svc.WithdrawRun(c.Actor(), id, reason) })
}

func (s *server) runDelete(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	if err := s.svc.DeleteRun(c.Actor(), id); err != nil {
		return err
	}
	return c.Redirect("/payments", "ok", "Draft deleted.")
}

func (s *server) runPaid(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	date := f.Date("date", "Day of payment", true)
	ref := f.Text("ref", "Reference", 80, false)
	if err := formFault(f); err != nil {
		return err
	}
	n, total, err := s.svc.PaySlips(c.Actor(), id, ticked(f, "p_"), date, ref)
	if err != nil {
		return err
	}
	return c.Redirect(path("/payments/%d", id), "ok", fmt.Sprintf("Marked as paid: %.2f in total, farmers: %d.", total, n))
}

func (s *server) slipView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.SlipByID(id)
	if err != nil {
		return err
	}
	return c.Render("slip", "Payment slip "+v.Farmer.Name, v)
}

func (s *server) slipHold(c *web.Ctx) error {
	f := c.Form()
	reason := f.Text("reason", "Reason", 200, true)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/slips/%d", "Payment put on hold.", func(id int64) error { return s.svc.HoldSlip(c.Actor(), id, reason) })
}

func (s *server) slipRelease(c *web.Ctx) error {
	return act(c, "/slips/%d", "Payment released.", func(id int64) error { return s.svc.HoldSlip(c.Actor(), id, "") })
}
