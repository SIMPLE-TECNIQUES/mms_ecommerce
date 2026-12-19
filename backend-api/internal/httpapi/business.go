package httpapi

import (
	"context"
	"mms-backend-api/internal/store"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type businessStore interface {
	BusinessMonth(context.Context, time.Time) (store.BusinessMonth, error)
	SetBusinessGoal(context.Context, string, string, int) error
	SaleProduct(context.Context, string, string) (store.BusinessEntry, error)
	AddBusinessEntry(context.Context, string, string, string, string) error
	VoidBusinessEntry(context.Context, string) error
}

var entryID = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")

func (s *Server) business(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	db, ok := s.store.(businessStore)
	if !ok {
		writeError(w, 503, "tracker unavailable")
		return
	}
	ctx := r.Context()
	month, err := time.Parse("2006-01", r.PathValue("month"))
	if err != nil || month.Year() < 2000 || month.Year() > 2100 {
		writeError(w, 400, "invalid month")
		return
	}
	validDay := func(day string) bool {
		d, e := time.Parse(time.DateOnly, day)
		return e == nil && d.Month() == month.Month() && d.Year() == month.Year()
	}
	validProduct := func(id, day string) bool {
		return id != "" && validDay(day) && day <= time.Now().In(time.FixedZone("IST", 19800)).Format(time.DateOnly)
	}
	switch r.Method {
	case "GET":
		if r.URL.Query().Has("productId") {
			id, day := strings.TrimSpace(r.URL.Query().Get("productId")), r.URL.Query().Get("day")
			if !validProduct(id, day) {
				writeError(w, 400, "invalid product ID or date")
				return
			}
			e, lookupErr := db.SaleProduct(ctx, id, day)
			if lookupErr == store.ErrNotFound {
				writeError(w, 404, "no active product on this date")
				return
			}
			if lookupErr != nil {
				writeError(w, 500, "product lookup failed")
				return
			}
			writeJSON(w, 200, e)
			return
		}
		var m store.BusinessMonth
		m, err = db.BusinessMonth(ctx, month)
		if err == nil {
			writeJSON(w, 200, m)
			return
		}
	case "PUT":
		var g struct {
			Start  string
			Target int
		}
		if !decodeJSON(w, r, &g, "invalid goal") {
			return
		}
		if !validDay(g.Start) || g.Target < 1 || g.Target > 3000 {
			writeError(w, 400, "invalid goal")
			return
		}
		err = db.SetBusinessGoal(ctx, month.Format(time.DateOnly), g.Start, g.Target)
	case "POST":
		var input struct {
			ProductID string `json:"productId"`
			Day       string `json:"day"`
		}
		if !decodeJSON(w, r, &input, "provide only productId and day") {
			return
		}
		key := r.Header.Get("Idempotency-Key")
		input.ProductID = strings.TrimSpace(input.ProductID)
		if !entryID.MatchString(key) || !validProduct(input.ProductID, input.Day) {
			writeError(w, 400, "invalid sale request")
			return
		}
		rep := "Local admin"
		if !s.hasLocalAdminToken(r) {
			session, sessionErr := s.store.SessionUser(ctx, bearerToken(r))
			if sessionErr != nil {
				writeError(w, 401, "sign in again")
				return
			}
			rep = session.User.Name
		}
		err = db.AddBusinessEntry(ctx, key, input.ProductID, input.Day, rep)
		if err == store.ErrNotFound {
			writeError(w, 404, "no active product on this date")
			return
		}
		if err == store.ErrConflict {
			writeError(w, 409, "sale request already used")
			return
		}
	case "DELETE":
		id := r.PathValue("id")
		if !entryID.MatchString(id) {
			writeError(w, 400, "invalid entry")
			return
		}
		err = db.VoidBusinessEntry(ctx, id)
	}
	if err != nil {
		writeError(w, 500, "tracker operation failed")
		return
	}
	w.WriteHeader(204)
}
