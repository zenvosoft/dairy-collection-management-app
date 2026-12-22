package domain

import (
	"math"
	"strings"
	"time"

	"zenvosoft.com/dairy-collection-management-app/internal/platform/store"
)

// save inserts a record without an ID or updates one, and writes the audit line.
func save[T any, P store.Row[T]](s *Service, tx *store.Tx, t *store.Table[T, P], v *T, actor, entity, detail string) error {
	action := "updated"
	meta := P(v).GetMeta()
	var err error
	if meta.ID == 0 {
		action, err = "created", t.Insert(tx, v)
	} else {
		err = t.Update(tx, v)
	}
	if err != nil {
		return err
	}
	return s.audit.Add(tx, actor, action, entity, meta.ID, detail)
}

// get reads one record in its own transaction.
func get[T any, P store.Row[T]](s *Service, t *store.Table[T, P], id int64) (T, error) {
	var out T
	err := s.db.View(func(tx *store.Tx) error {
		var err error
		out, err = t.Get(tx, id)
		return err
	})
	return out, err
}

// index maps the IDs of a table to its records.
func index[T any, P store.Row[T]](tx *store.Tx, t *store.Table[T, P]) map[int64]T {
	rows := t.List(tx, nil)
	out := make(map[int64]T, len(rows))
	for i := range rows {
		out[P(&rows[i]).GetMeta().ID] = rows[i]
	}
	return out
}

// Today is local midnight at the start of the current day.
func Today() time.Time { return midnight(time.Now()) }

func midnight(t time.Time) time.Time {
	y, m, d := t.Local().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

func sameDay(a, b time.Time) bool { return midnight(a).Equal(midnight(b)) }

// within reports whether t lies in [from, to). Zero limits are open.
func within(t, from, to time.Time) bool {
	return (from.IsZero() || !t.Before(from)) && (to.IsZero() || t.Before(to))
}

// has is a case-insensitive "contains" for searches.
func has(text, q string) bool {
	return q == "" || strings.Contains(strings.ToLower(text), strings.ToLower(q))
}

// code normalises short codes.
func code(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// round2 rounds money, litres and percentages to two decimals, halves up.
func round2(v float64) float64 { return math.Round(v*100+1e-7) / 100 }

func ratio(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}

func day(t time.Time) string { return t.Local().Format("Mon 2 Jan 2006") }
