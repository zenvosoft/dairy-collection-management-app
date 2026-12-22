// Command dairy-collection-management-app records the milk of farmers by shift,
// prices it by fat and solids, follows it to the dairy and pays the farmers.
package main

import (
	"log"

	"zenvosoft.com/dairy-collection-management-app/internal/domain"
	"zenvosoft.com/dairy-collection-management-app/internal/handlers"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/auth"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/web"
	"zenvosoft.com/dairy-collection-management-app/ui"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	app, err := web.New(web.Config{
		Name:      "Dairy Collection",
		Tagline:   "Every litre weighed, tested, priced and paid.",
		Accent:    "#1d5f8a",
		Port:      8077,
		RoleNames: map[string]string{auth.Operator: "Collection clerk", auth.Supervisor: "Manager"},
		Nav: []web.NavItem{
			{Label: "Dashboard", Path: "/dashboard", Role: auth.Viewer},
			{Label: "Shifts", Path: "/shifts", Role: auth.Viewer},
			{Label: "Tanker loads", Path: "/loads", Role: auth.Viewer},
			{Label: "Farmers", Path: "/farmers", Role: auth.Viewer},
			{Label: "Payments", Path: "/payments", Role: auth.Viewer},
			{Label: "Price charts", Path: "/charts", Role: auth.Viewer},
			{Label: "Centres", Path: "/centres", Role: auth.Viewer},
			{Label: "Milk report", Path: "/reports", Role: auth.Viewer},
			{Label: "Losses", Path: "/reports/losses", Role: auth.Viewer},
			{Label: "Settings", Path: "/settings", Role: auth.Supervisor},
		},
		Templates: ui.Templates,
		Static:    ui.Static,
	})
	if err != nil {
		return err
	}
	handlers.Register(app, domain.New(app.DB, app.Audit))
	return app.Run()
}
