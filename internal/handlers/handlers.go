// Package handlers connects the web pages and the API to the domain.
package handlers

import (
	"zenvosoft.com/dairy-collection-management-app/internal/domain"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/auth"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/web"
)

type server struct {
	svc *domain.Service
}

// Register adds every route of the application.
func Register(app *web.App, svc *domain.Service) {
	s := &server{svc: svc}

	app.Page("GET /dashboard", auth.Viewer, s.dashboard)

	app.Page("GET /shifts", auth.Viewer, s.shiftList)
	app.Page("GET /shifts/new", auth.Operator, s.shiftNew)
	app.Page("POST /shifts/new", auth.Operator, s.shiftCreate)
	app.Page("GET /shifts/{id}", auth.Viewer, s.shiftView)
	app.Page("GET /shifts/{id}/export.csv", auth.Viewer, s.shiftExport)
	app.Page("POST /shifts/{id}/deliveries", auth.Operator, s.deliveryCreate)
	app.Page("GET /shifts/{id}/import", auth.Operator, s.importForm)
	app.Page("POST /shifts/{id}/import", auth.Operator, s.importDeliveries)
	app.Page("POST /shifts/{id}/close", auth.Operator, s.shiftClose)
	app.Page("POST /shifts/{id}/reopen", auth.Supervisor, s.shiftReopen)

	app.Page("GET /deliveries/{id}", auth.Viewer, s.deliveryView)
	app.Page("GET /deliveries/{id}/edit", auth.Operator, s.deliveryEdit)
	app.Page("POST /deliveries/{id}/edit", auth.Operator, s.deliveryUpdate)
	app.Page("POST /deliveries/{id}/void", auth.Operator, s.deliveryVoid)

	app.Page("GET /loads", auth.Viewer, s.loadList)
	app.Page("GET /loads/new", auth.Operator, s.loadNew)
	app.Page("POST /loads/new", auth.Operator, s.loadCreate)
	app.Page("GET /loads/{id}", auth.Viewer, s.loadView)
	app.Page("POST /loads/{id}/receive", auth.Operator, s.loadReceive)
	app.Page("POST /loads/{id}/recall", auth.Supervisor, s.loadRecall)

	app.Page("GET /farmers", auth.Viewer, s.farmerList)
	app.Page("GET /farmers/export.csv", auth.Viewer, s.farmerExport)
	app.Page("GET /farmers/new", auth.Operator, s.farmerNew)
	app.Page("POST /farmers/new", auth.Operator, s.farmerCreate)
	app.Page("GET /farmers/{id}", auth.Viewer, s.farmerView)
	app.Page("GET /farmers/{id}/edit", auth.Operator, s.farmerEdit)
	app.Page("POST /farmers/{id}/edit", auth.Operator, s.farmerUpdate)
	app.Page("POST /farmers/{id}/charges", auth.Supervisor, s.chargeCreate)
	app.Page("POST /farmers/{id}/charges/{line}/cancel", auth.Supervisor, s.chargeCancel)

	app.Page("GET /payments", auth.Viewer, s.runList)
	app.Page("GET /payments/new", auth.Supervisor, s.runNew)
	app.Page("POST /payments/new", auth.Supervisor, s.runCreate)
	app.Page("GET /payments/{id}", auth.Viewer, s.runView)
	app.Page("GET /payments/{id}/export.csv", auth.Viewer, s.runExport)
	app.Page("POST /payments/{id}/approve", auth.Supervisor, s.runApprove)
	app.Page("POST /payments/{id}/withdraw", auth.Supervisor, s.runWithdraw)
	app.Page("POST /payments/{id}/delete", auth.Supervisor, s.runDelete)
	app.Page("POST /payments/{id}/paid", auth.Supervisor, s.runPaid)
	app.Page("GET /slips/{id}", auth.Viewer, s.slipView)
	app.Page("POST /slips/{id}/hold", auth.Supervisor, s.slipHold)
	app.Page("POST /slips/{id}/release", auth.Supervisor, s.slipRelease)

	app.Page("GET /charts", auth.Viewer, s.chartList)
	app.Page("GET /charts/new", auth.Supervisor, s.chartNew)
	app.Page("POST /charts/new", auth.Supervisor, s.chartCreate)
	app.Page("GET /charts/{id}", auth.Viewer, s.chartView)
	app.Page("GET /charts/{id}/edit", auth.Supervisor, s.chartEdit)
	app.Page("POST /charts/{id}/edit", auth.Supervisor, s.chartUpdate)
	app.Page("POST /charts/{id}/table", auth.Supervisor, s.chartTable)
	app.Page("POST /charts/{id}/approve", auth.Supervisor, s.chartApprove)
	app.Page("POST /charts/{id}/withdraw", auth.Supervisor, s.chartWithdraw)

	app.Page("GET /centres", auth.Viewer, s.centreList)
	app.Page("GET /centres/new", auth.Supervisor, s.centreNew)
	app.Page("POST /centres/new", auth.Supervisor, s.centreCreate)
	app.Page("GET /centres/{id}/edit", auth.Supervisor, s.centreEdit)
	app.Page("POST /centres/{id}/edit", auth.Supervisor, s.centreUpdate)

	app.Page("GET /reports", auth.Viewer, s.report)
	app.Page("GET /reports/export.csv", auth.Viewer, s.reportExport)
	app.Page("GET /reports/losses", auth.Viewer, s.losses)
	app.Page("GET /reports/losses.csv", auth.Viewer, s.lossesExport)
	app.Page("GET /settings", auth.Supervisor, s.settingsForm)
	app.Page("POST /settings", auth.Supervisor, s.settingsSave)

	app.API("GET /api/v1/farmers", auth.Viewer, s.apiFarmers)
	app.API("GET /api/v1/shift", auth.Viewer, s.apiShift)
	app.API("POST /api/v1/deliveries", auth.Operator, s.apiDeliveryCreate)
	app.API("GET /api/v1/milk", auth.Viewer, s.apiMilk)
}

type dashboardPage struct {
	domain.Dashboard
	Chart []web.Point
}

func (s *server) dashboard(c *web.Ctx) error {
	x, err := s.svc.DashboardData()
	if err != nil {
		return err
	}
	d := dashboardPage{Dashboard: x}
	for _, r := range x.Days {
		d.Chart = append(d.Chart, web.Point{Label: r.Date.Format("Mon 2 Jan"), Value: r.Litres, Text: web.FormatFloat(r.Litres) + " l"})
	}
	return c.Render("dashboard", "Dashboard", d)
}

func (s *server) settingsForm(c *web.Ctx) error {
	x, err := s.svc.Config()
	if err != nil {
		return err
	}
	return c.Render("settings", "Settings", web.NewForm(map[string]string{
		"clr_factor": web.FormatFloat(x.CLRFactor), "fat_factor": web.FormatFloat(x.FatFactor), "constant": web.FormatFloat(x.Constant),
		"density": web.FormatFloat(x.Density), "max_temp": web.FormatFloat(x.MaxTemp), "max_deduct": web.FormatFloat(x.MaxDeduct),
		"deviation": web.FormatFloat(x.Deviation), "loss_limit": web.FormatFloat(x.LossLimit), "wait_limit": whole(x.WaitLimit),
		"clerk_days": whole(x.ClerkDays), "receipt_top": x.ReceiptTop,
	}))
}

func (s *server) settingsSave(c *web.Ctx) error {
	f := c.Form()
	in := domain.Settings{
		CLRFactor:  f.Float("clr_factor", "Factor for CLR", 0.1, 0.5, true),
		FatFactor:  f.Float("fat_factor", "Factor for fat", 0, 1.5, true),
		Constant:   f.Float("constant", "Constant", 0, 2, true),
		Density:    f.Float("density", "Density", 1, 1.05, true),
		MaxTemp:    f.Float("max_temp", "Temperature", 0, 50, false),
		MaxDeduct:  f.Float("max_deduct", "Deductions", 0, 100, true),
		Deviation:  f.Float("deviation", "Deviation", 0, 200, false),
		LossLimit:  f.Float("loss_limit", "Loss", 0, 20, true),
		WaitLimit:  f.Int("wait_limit", "Waiting time", 0, 240, false),
		ClerkDays:  f.Int("clerk_days", "Days", 0, 31, false),
		ReceiptTop: f.Text("receipt_top", "Receipt heading", 120, false),
	}
	if f.OK() {
		err := s.svc.SaveConfig(c.Actor(), in)
		if err == nil {
			return c.Redirect("/settings", "ok", "Settings saved. Milk already entered keeps its figures.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("settings", "Settings", f)
}
