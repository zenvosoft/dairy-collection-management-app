package handlers

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/dairy-collection-management-app/internal/domain"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/fault"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/store"
	"zenvosoft.com/dairy-collection-management-app/internal/platform/web"
)

// recordForm is the data of an add or edit page.
type recordForm struct {
	F       *web.Form
	Title   string
	Action  string
	Back    string
	New     bool
	Choices map[string][]web.Option
}

// newRecord describes the form for a record below base; id 0 adds one.
func newRecord(f *web.Form, base, noun string, id int64) recordForm {
	if id == 0 {
		return recordForm{F: f, Title: "Add " + noun, Action: base + "/new", Back: base, New: true}
	}
	return recordForm{F: f, Title: "Edit " + noun, Action: fmt.Sprintf("%s/%d/edit", base, id), Back: base}
}

// formFault turns the errors of a small form without its own page into one
// message, which is shown on the page the form came from.
func formFault(f *web.Form) error {
	if f.OK() {
		return nil
	}
	messages := make([]string, 0, len(f.Errors))
	for _, m := range f.Errors {
		messages = append(messages, m)
	}
	slices.Sort(messages)
	return fault.Invalid("", "%s", messages[0])
}

// lineID reads the {line} path value.
func lineID(c *web.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.R.PathValue("line"), 10, 64)
	if err != nil || id < 1 {
		return 0, store.ErrNotFound
	}
	return id, nil
}

// ticked returns the record IDs of ticked boxes named PREFIX and an ID.
func ticked(f *web.Form, prefix string) []int64 {
	var out []int64
	for name := range f.Values {
		rest, ok := strings.CutPrefix(name, prefix)
		if !ok || !f.Bool(name) {
			continue
		}
		if id, err := strconv.ParseInt(rest, 10, 64); err == nil && id > 0 {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// queryDate reads a local calendar date from the address, or the zero time.
func queryDate(c *web.Ctx, name string) time.Time {
	t, err := time.ParseInLocation("2006-01-02", c.Query(name), time.Local)
	if err != nil {
		return time.Time{}
	}
	return t
}

// dayAfter turns an inclusive end date into an exclusive limit.
func dayAfter(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.AddDate(0, 0, 1)
}

// period reads from and to, defaulting to the last 30 days. Both are dates.
func period(c *web.Ctx) (from, to time.Time) {
	if to = queryDate(c, "to"); to.IsZero() {
		to = domain.Today()
	}
	if from = queryDate(c, "from"); from.IsZero() {
		from = to.AddDate(0, 0, -29)
	}
	return from, to
}

func exportLink(c *web.Ctx, path string) string {
	if c.R.URL.RawQuery == "" {
		return path
	}
	return path + "?" + c.R.URL.RawQuery
}

func whole(n int64) string { return strconv.FormatInt(n, 10) }

// fixed prints a number with a fixed number of decimals, rounding halves up
// as the pages do.
func fixed(v float64, digits int) string {
	p := math.Pow10(digits)
	return strconv.FormatFloat(math.Round(v*p)/p, 'f', digits, 64)
}

func path(format string, id int64) string { return fmt.Sprintf(format, id) }

// act runs a change on the record in the address and returns to page.
func act(c *web.Ctx, page, done string, change func(id int64) error) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	if err := change(id); err != nil {
		return err
	}
	return c.Redirect(path(page, id), "ok", done)
}
