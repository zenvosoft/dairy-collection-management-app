package handlers

import (
	"slices"

	"zenvosoft.com/dairy-collection-management-app/internal/domain"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/web"
)

var reportGroups = []web.Option{
	{Value: domain.ByDay, Label: "Day"}, {Value: domain.ByFarmer, Label: "Farmer"},
	{Value: domain.ByCentre, Label: "Centre"}, {Value: domain.ByMilk, Label: "Kind of milk"},
}

type reportPage struct {
	filterPage[domain.GroupRow]
	Total  domain.Sum
	Groups []web.Option
	By     string // heading of the first column
}

func (s *server) reportData(c *web.Ctx) (reportPage, error) {
	x, centre, from, to, err := filtered[domain.GroupRow](s, c)
	d := reportPage{filterPage: x, Groups: reportGroups}
	if err != nil {
		return d, err
	}
	by := c.Query("by")
	if !slices.ContainsFunc(reportGroups, func(o web.Option) bool { return o.Value == by }) {
		by = domain.ByDay
	}
	d.F.Values.Set("by", by)
	for _, o := range reportGroups {
		if o.Value == by {
			d.By = o.Label
		}
	}
	d.Export = exportLink(c, "/reports/export.csv")
	d.Rows, d.Total, err = s.svc.Report(by, centre, from, to)
	return d, err
}

func (s *server) report(c *web.Ctx) error {
	d, err := s.reportData(c)
	if err != nil {
		return err
	}
	return c.Render("reports", "Milk report", d)
}

func (s *server) reportExport(c *web.Ctx) error {
	d, err := s.reportData(c)
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(d.Rows))
	for _, r := range d.Rows {
		out = append(out, []string{
			r.Name, whole(int64(r.Count)), whole(int64(r.Rejected)), fixed(r.Litres, 2), fixed(r.Kg, 2), fixed(r.AvgFat(), 2), fixed(r.AvgSNF(), 2),
			fixed(r.FatKg, 3), fixed(r.SNFKg, 3), fixed(r.Rate(), 2), fixed(r.Amount, 2),
		})
	}
	return c.CSV("milk-report.csv", []string{"group", "deliveries", "rejected", "litres", "kg", "fat", "snf", "fat_kg", "snf_kg", "average_rate", "amount"}, out)
}

type lossPage struct {
	filterPage[domain.LoadRow]
	Total domain.LoadTotal
}

func (s *server) lossData(c *web.Ctx) (lossPage, error) {
	x, centre, from, to, err := filtered[domain.LoadRow](s, c)
	d := lossPage{filterPage: x}
	if err != nil {
		return d, err
	}
	d.Export = exportLink(c, "/reports/losses.csv")
	d.Rows, d.Total, err = s.svc.Losses(centre, from, to)
	return d, err
}

func (s *server) losses(c *web.Ctx) error {
	d, err := s.lossData(c)
	if err != nil {
		return err
	}
	return c.Render("losses", "Losses between farmer and dairy", d)
}

func (s *server) lossesExport(c *web.Ctx) error {
	d, err := s.lossData(c)
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(d.Rows))
	for _, l := range d.Rows {
		out = append(out, []string{
			l.Number(), l.Centre.Code, l.Tanker, web.FormatDateTime(l.LeftAt), web.FormatDateTime(l.ArrivedAt), l.StatusText(),
			fixed(l.Sent.Litres, 2), fixed(l.Dip, 2), fixed(l.Load.Litres, 2), fixed(l.Lost(), 2), fixed(l.LostPct(), 2),
			fixed(l.Sent.AvgFat(), 2), fixed(l.Fat, 2), fixed(l.LostFat(), 3), fixed(l.Sent.AvgSNF(), 2), fixed(l.SNF, 2), fixed(l.LostSNF(), 3), l.Note,
		})
	}
	return c.CSV("losses.csv", []string{
		"load", "centre", "tanker", "left", "arrived", "status", "receipts_l", "loaded_l", "dairy_l", "lost_l", "lost_pct",
		"receipts_fat", "dairy_fat", "lost_fat_kg", "receipts_snf", "dairy_snf", "lost_snf_kg", "note",
	}, out)
}
