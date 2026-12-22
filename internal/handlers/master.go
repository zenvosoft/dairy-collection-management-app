package handlers

import (
	"time"

	"zenvosoft.com/dairy-collection-management-app/internal/domain"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/web"
)

var (
	milkTypes = []web.Option{
		{Value: domain.Cow, Label: "Cow"}, {Value: domain.Buffalo, Label: "Buffalo"},
		{Value: domain.Goat, Label: "Goat"}, {Value: domain.Mixed, Label: "Mixed"},
	}
	payMethods  = []web.Option{{Value: "cash", Label: "Cash"}, {Value: "bank", Label: "Bank transfer"}, {Value: "mobile", Label: "Mobile money"}}
	chargeKinds = []web.Option{
		{Value: domain.ChargeAdvance, Label: "Advance"}, {Value: domain.ChargeFeed, Label: "Feed"},
		{Value: domain.ChargeVet, Label: "Veterinary"}, {Value: domain.ChargeOther, Label: "Other deduction"},
		{Value: domain.ChargeBonus, Label: "Bonus for the farmer"},
	}
	chartKinds = []web.Option{{Value: domain.ByFormula, Label: "Formula"}, {Value: domain.ByTable, Label: "Table from a file"}}
	chartUnits = []web.Option{{Value: domain.PerLitre, Label: "Litre"}, {Value: domain.PerKg, Label: "Kilogram"}}
)

// centreOptions lists centres for a choice. Those not in use are left out
// unless they are the one chosen.
func (s *server) centreOptions(chosen string) ([]web.Option, error) {
	rows, err := s.svc.Centres(false)
	var out []web.Option
	for _, x := range rows {
		if x.Active || web.IDString(x.ID) == chosen {
			out = append(out, web.Option{Value: web.IDString(x.ID), Label: x.Name})
		}
	}
	return out, err
}

func (s *server) centreList(c *web.Ctx) error {
	rows, err := s.svc.Centres(false)
	if err != nil {
		return err
	}
	return c.Render("centres", "Centres", rows)
}

func (s *server) centreNew(c *web.Ctx) error {
	d := newRecord(web.NewForm(map[string]string{"active": "on"}), "/centres", "centre", 0)
	return c.Render("centre_form", d.Title, d)
}

func (s *server) centreCreate(c *web.Ctx) error { return s.centreSave(c, 0) }

func (s *server) centreEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	x, err := s.svc.CentreByID(id)
	if err != nil {
		return err
	}
	d := newRecord(web.NewForm(map[string]string{
		"code": x.Code, "name": x.Name, "capacity": web.FormatFloat(x.Capacity), "active": web.Checked(x.Active),
	}), "/centres", "centre", id)
	return c.Render("centre_form", d.Title, d)
}

func (s *server) centreUpdate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	return s.centreSave(c, id)
}

func (s *server) centreSave(c *web.Ctx, id int64) error {
	f := c.Form()
	in := domain.Centre{
		Code:     f.Text("code", "Code", 20, true),
		Name:     f.Text("name", "Name", 80, true),
		Capacity: f.Float("capacity", "Capacity", 1, 1_000_000, true),
		Active:   f.Bool("active"),
	}
	if f.OK() {
		err := s.svc.SaveCentre(c.Actor(), id, in)
		if err == nil {
			return c.Redirect("/centres", "ok", "Centre saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	d := newRecord(f, "/centres", "centre", id)
	return c.RenderInvalid("centre_form", d.Title, d)
}

type farmerListPage struct {
	F       *web.Form
	Rows    []domain.FarmerRow
	Pager   web.Pager
	Centres []web.Option
	Export  string
}

func (s *server) farmerRows(c *web.Ctx) ([]domain.FarmerRow, *web.Form, error) {
	f := web.NewForm(map[string]string{"q": c.Query("q"), "centre": c.Query("centre"), "active": c.Query("active")})
	rows, err := s.svc.Farmers(c.Query("q"), queryID(c, "centre"), f.Bool("active"))
	return rows, f, err
}

func (s *server) farmerList(c *web.Ctx) error {
	rows, f, err := s.farmerRows(c)
	if err != nil {
		return err
	}
	d := farmerListPage{F: f, Export: exportLink(c, "/farmers/export.csv")}
	if d.Centres, err = s.centreOptions(f.Get("centre")); err != nil {
		return err
	}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("farmers", "Farmers", d)
}

func (s *server) farmerExport(c *web.Ctx) error {
	rows, _, err := s.farmerRows(c)
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, []string{
			r.Code, r.Name, r.Centre.Code, r.Milk, r.Phone, r.Method, r.Account, fixed(r.Unpaid, 2), fixed(r.Due, 2), fixed(r.Owes, 2), fixed(r.Balance(), 2), web.FormatDate(r.Last),
		})
	}
	return c.CSV("farmers.csv", []string{"code", "name", "centre", "milk", "phone", "paid_by", "account", "milk_not_settled", "slips_to_pay", "deductions_open", "balance", "last_delivery"}, out)
}

func (s *server) farmerPage(f *web.Form, id int64) (recordForm, error) {
	d := newRecord(f, "/farmers", "farmer", id)
	if id != 0 {
		d.Back = path("/farmers/%d", id)
	}
	centres, err := s.centreOptions(f.Get("centre_id"))
	d.Choices = map[string][]web.Option{"centre": centres, "milk": milkTypes, "method": payMethods}
	return d, err
}

func (s *server) farmerNew(c *web.Ctx) error {
	d, err := s.farmerPage(web.NewForm(map[string]string{"active": "on", "milk": domain.Cow, "method": "cash", "centre_id": c.Query("centre")}), 0)
	if err != nil {
		return err
	}
	return c.Render("farmer_form", d.Title, d)
}

func (s *server) farmerCreate(c *web.Ctx) error { return s.farmerSave(c, 0) }

func (s *server) farmerEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	x, err := s.svc.FarmerByID(id, time.Time{}, time.Time{})
	if err != nil {
		return err
	}
	d, err := s.farmerPage(web.NewForm(map[string]string{
		"code": x.Code, "name": x.Name, "centre_id": web.IDString(x.CentreID), "milk": x.Milk, "phone": x.Phone,
		"method": x.Method, "account": x.Account, "active": web.Checked(x.Active),
	}), id)
	if err != nil {
		return err
	}
	return c.Render("farmer_form", d.Title, d)
}

func (s *server) farmerUpdate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	return s.farmerSave(c, id)
}

func (s *server) farmerSave(c *web.Ctx, id int64) error {
	f := c.Form()
	in := domain.Farmer{
		Code:     f.Text("code", "Code", 20, true),
		Name:     f.Text("name", "Name", 80, true),
		CentreID: f.ID("centre_id", "Centre", true),
		Milk:     f.Choice("milk", "Milk", milkTypes, true),
		Phone:    f.Text("phone", "Phone", 40, false),
		Method:   f.Choice("method", "Way of payment", payMethods, true),
		Account:  f.Text("account", "Account", 60, false),
		Active:   f.Bool("active"),
	}
	if f.OK() {
		saved, err := s.svc.SaveFarmer(c.Actor(), id, in)
		if err == nil {
			return c.Redirect(path("/farmers/%d", saved), "ok", "Farmer saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	d, err := s.farmerPage(f, id)
	if err != nil {
		return err
	}
	return c.RenderInvalid("farmer_form", d.Title, d)
}

type farmerData struct {
	domain.FarmerView
	F     *web.Form
	Kinds []web.Option
	Entry *web.Form
	Shown []domain.DeliveryRow
	Pager web.Pager
	From  time.Time
	To    time.Time
}

func (s *server) farmerView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	from, to := period(c)
	v, err := s.svc.FarmerByID(id, from, dayAfter(to))
	if err != nil {
		return err
	}
	d := farmerData{FarmerView: v, Kinds: chargeKinds, From: from, To: to}
	d.F = web.NewForm(map[string]string{"from": web.FormatDate(from), "to": web.FormatDate(to)})
	d.Entry = web.NewForm(map[string]string{"date": web.FormatDate(domain.Today()), "kind": domain.ChargeAdvance})
	d.Shown, d.Pager = web.Paginate(c, v.Deliveries, 62)
	return c.Render("farmer", v.Name, d)
}

func (s *server) chargeCreate(c *web.Ctx) error {
	f := c.Form()
	in := domain.Charge{
		Kind:       f.Choice("kind", "Kind", chargeKinds, true),
		Date:       f.Date("date", "Day", true),
		Amount:     f.Float("amount", "Amount", 0.01, 10_000_000, true),
		Instalment: f.Float("instalment", "Instalment", 0, 10_000_000, false),
		Note:       f.Text("note", "Note", 120, true),
	}
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/farmers/%d", "Entry booked.", func(id int64) error {
		in.FarmerID = id
		return s.svc.AddCharge(c.Actor(), in)
	})
}

func (s *server) chargeCancel(c *web.Ctx) error {
	line, err := lineID(c)
	if err != nil {
		return err
	}
	return act(c, "/farmers/%d", "Entry cancelled.", func(id int64) error { return s.svc.CancelCharge(c.Actor(), id, line) })
}

func (s *server) chartList(c *web.Ctx) error {
	rows, err := s.svc.Charts()
	if err != nil {
		return err
	}
	return c.Render("charts", "Price charts", rows)
}

func chartPage(f *web.Form, id int64) recordForm {
	d := newRecord(f, "/charts", "price chart", id)
	if id != 0 {
		d.Back = path("/charts/%d", id)
	}
	d.Choices = map[string][]web.Option{"milk": milkTypes, "kind": chartKinds, "unit": chartUnits}
	return d
}

func (s *server) chartNew(c *web.Ctx) error {
	d := chartPage(web.NewForm(map[string]string{"milk": domain.Cow, "kind": domain.ByFormula, "unit": domain.PerLitre, "from": web.FormatDate(domain.Today())}), 0)
	return c.Render("chart_form", d.Title, d)
}

func (s *server) chartCreate(c *web.Ctx) error { return s.chartSave(c, 0) }

func (s *server) chartEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	x, err := s.svc.ChartByID(id)
	if err != nil {
		return err
	}
	d := chartPage(web.NewForm(map[string]string{
		"name": x.Name, "milk": x.Milk, "kind": x.Kind, "unit": x.Unit, "from": web.FormatDate(x.From),
		"fat_price": web.FormatFloat(x.FatPrice), "snf_price": web.FormatFloat(x.SNFPrice), "base": web.FormatFloat(x.Base),
		"min_fat": web.FormatFloat(x.MinFat), "min_snf": web.FormatFloat(x.MinSNF),
	}), id)
	return c.Render("chart_form", d.Title, d)
}

func (s *server) chartUpdate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	return s.chartSave(c, id)
}

func (s *server) chartSave(c *web.Ctx, id int64) error {
	f := c.Form()
	in := domain.Chart{
		Name:     f.Text("name", "Name", 80, true),
		Milk:     f.Choice("milk", "Milk", milkTypes, true),
		Kind:     f.Choice("kind", "Kind", chartKinds, true),
		Unit:     f.Choice("unit", "Price for", chartUnits, true),
		From:     f.Date("from", "Valid from", true),
		FatPrice: f.Float("fat_price", "Price for fat", 0, 100_000, false),
		SNFPrice: f.Float("snf_price", "Price for SNF", 0, 100_000, false),
		Base:     f.Float("base", "Fixed part", 0, 100_000, false),
		MinFat:   f.Float("min_fat", "Lowest fat", 0, 15, false),
		MinSNF:   f.Float("min_snf", "Lowest SNF", 0, 14, false),
	}
	if in.Kind == domain.ByFormula && in.FatPrice == 0 && in.SNFPrice == 0 && in.Base == 0 && f.OK() {
		f.Fail("fat_price", "Enter at least one price.")
	}
	if f.OK() {
		saved, err := s.svc.SaveChart(c.Actor(), id, in)
		if err == nil {
			text := "Price chart saved. Check it, then approve it."
			if in.Kind == domain.ByTable {
				text = "Price chart saved. Load its table now."
			}
			return c.Redirect(path("/charts/%d", saved), "ok", text)
		}
		if !f.Absorb(err) {
			return err
		}
	}
	d := chartPage(f, id)
	return c.RenderInvalid("chart_form", d.Title, d)
}

type chartData struct {
	domain.ChartView
	F *web.Form
	// What a reading would cost.
	Fat, SNF, Price float64
	Tried           bool
	TryError        string
}

func (s *server) chartView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.ChartByID(id)
	if err != nil {
		return err
	}
	d := chartData{ChartView: v, F: &web.Form{Values: c.R.URL.Query(), Errors: map[string]string{}}}
	if c.Query("fat") != "" && v.Ready() {
		d.Fat, d.SNF = d.F.Float("fat", "Fat", 0, 15, true), d.F.Float("snf", "SNF", 0, 14, true)
		if d.F.OK() {
			if d.Price, err = v.RateFor(d.Fat, d.SNF); err != nil {
				d.TryError = err.Error()
			} else {
				d.Tried = true
			}
		}
	}
	return c.Render("chart", v.Name, d)
}

func (s *server) chartTable(c *web.Ctx) error {
	f := c.Form()
	raw := []byte(f.Get("text"))
	if file, err := c.Upload("file"); err == nil && len(file) > 0 {
		raw = file
	}
	if len(raw) == 0 {
		f.Fail("file", "Choose a file or paste its lines.")
	}
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/charts/%d", "Table loaded. Check some prices, then approve the chart.", func(id int64) error {
		return s.svc.LoadTable(c.Actor(), id, raw)
	})
}

func (s *server) chartApprove(c *web.Ctx) error {
	return act(c, "/charts/%d", "Price chart approved.", func(id int64) error { return s.svc.ApproveChart(c.Actor(), id) })
}

func (s *server) chartWithdraw(c *web.Ctx) error {
	f := c.Form()
	reason := f.Text("reason", "Reason", 200, true)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/charts/%d", "Price chart withdrawn.", func(id int64) error { return s.svc.WithdrawChart(c.Actor(), id, reason) })
}
