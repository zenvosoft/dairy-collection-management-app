package handlers

import (
	"cmp"
	"slices"

	"zenvosoft.com/dairy-collection-management-app/internal/domain"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/fault"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/web"
)

type apiFarmer struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Milk string `json:"milk"`
}

// apiFarmers lists the farmers of a centre, for the memory of a weighing unit.
func (s *server) apiFarmers(c *web.Ctx) error {
	rows, err := s.svc.Farmers("", 0, true)
	if err != nil {
		return err
	}
	out := []apiFarmer{}
	for _, f := range rows {
		if c.Query("centre") == "" || f.Centre.Code == c.Query("centre") {
			out = append(out, apiFarmer{f.Code, f.Name, f.Milk})
		}
	}
	return c.JSON(200, map[string]any{"farmers": out})
}

type apiDelivery struct {
	Number string  `json:"number"`
	Farmer string  `json:"farmer,omitempty"`
	Milk   string  `json:"milk"`
	Status string  `json:"status"`
	Litres float64 `json:"litres"`
	Kg     float64 `json:"kg"`
	Fat    float64 `json:"fat"`
	SNF    float64 `json:"snf"`
	Rate   float64 `json:"rate"`
	Amount float64 `json:"amount"`
	Remark string  `json:"remark,omitempty"`
	Ref    string  `json:"reference,omitempty"`
}

func toAPI(d domain.Delivery, farmer string) apiDelivery {
	return apiDelivery{d.Number(), farmer, d.Milk, d.Status, d.Litres, d.Kg, d.Fat, d.SNF, d.Rate, d.Amount, d.Flag, d.Ref}
}

func (s *server) apiShift(c *web.Ctx) error {
	x, err := s.svc.OpenShiftAt(c.Query("centre"))
	if err != nil {
		return err
	}
	v, err := s.svc.ShiftByID(x.ID)
	if err != nil {
		return err
	}
	out := []apiDelivery{}
	for _, d := range v.Deliveries {
		out = append(out, toAPI(d.Delivery, d.Farmer.Code))
	}
	return c.JSON(200, map[string]any{
		"centre": v.Centre.Code, "date": web.FormatDate(v.Date), "session": v.Session,
		"litres": v.Litres, "amount": v.Amount, "tank_litres": v.Tank, "tank_free": v.Free(), "deliveries": out,
	})
}

// apiDeliveryCreate takes one weighing. It answers 201 for a new delivery and
// 200 when the reference was already known.
func (s *server) apiDeliveryCreate(c *web.Ctx) error {
	var in struct {
		Centre string  `json:"centre"`
		Farmer string  `json:"farmer"`
		Milk   string  `json:"milk"`
		Litres float64 `json:"litres"`
		Fat    float64 `json:"fat"`
		SNF    float64 `json:"snf"`
		CLR    float64 `json:"clr"`
		Temp   float64 `json:"temp"`
		Second bool    `json:"second"`
		Ref    string  `json:"reference"`
	}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	known := slices.ContainsFunc(milkTypes, func(o web.Option) bool { return o.Value == in.Milk })
	switch {
	case in.Ref == "" || len(in.Ref) > 60:
		return fault.Invalid("reference", "Send a reference of up to 60 characters that is different for each weighing.")
	case in.Milk != "" && !known:
		return fault.Invalid("milk", "Milk must be cow, buffalo, goat or mixed.")
	case in.Litres > 100_000 || in.Fat < 0 || in.SNF < 0 || in.CLR < 0 || in.CLR > 45 || in.Temp < 0 || in.Temp > 60:
		return fault.Invalid("", "A reading is out of range.")
	}
	// A unit may repeat its last weighing after the shift was closed.
	if old, found, err := s.svc.DeliveryByRef(in.Ref); err != nil || found {
		if err != nil {
			return err
		}
		return c.JSON(200, toAPI(old, ""))
	}
	shift, err := s.svc.OpenShiftAt(in.Centre)
	if err != nil {
		return err
	}
	d, repeated, err := s.svc.AddDelivery(c.Actor(), shift.ID, domain.DeliveryInput{
		Farmer: in.Farmer, Milk: in.Milk, Litres: in.Litres, Fat: in.Fat, SNF: in.SNF, CLR: in.CLR, Temp: in.Temp, Second: in.Second, Ref: in.Ref,
	})
	if err != nil {
		return err
	}
	out := toAPI(d, "")
	if repeated {
		return c.JSON(200, out)
	}
	return c.JSON(201, out)
}

// apiMilk returns the milk report.
func (s *server) apiMilk(c *web.Ctx) error {
	from, to := period(c)
	by := cmp.Or(c.Query("by"), domain.ByDay)
	if !slices.ContainsFunc(reportGroups, func(o web.Option) bool { return o.Value == by }) {
		return fault.Invalid("by", "Send by as day, farmer, centre or milk.")
	}
	rows, total, err := s.svc.Report(by, 0, from, dayAfter(to))
	if err != nil {
		return err
	}
	type line struct {
		Name       string  `json:"name"`
		Deliveries int     `json:"deliveries"`
		Litres     float64 `json:"litres"`
		FatKg      float64 `json:"fat_kg"`
		SNFKg      float64 `json:"snf_kg"`
		Amount     float64 `json:"amount"`
	}
	out := make([]line, 0, len(rows))
	for _, r := range rows {
		out = append(out, line{r.Name, r.Count, r.Litres, r.FatKg, r.SNFKg, r.Amount})
	}
	return c.JSON(200, map[string]any{
		"from": web.FormatDate(from), "to": web.FormatDate(to), "by": by, "rows": out, "litres": total.Litres, "amount": total.Amount,
	})
}
