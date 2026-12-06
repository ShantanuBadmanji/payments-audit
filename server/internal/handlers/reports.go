package handlers

import (
	"bytes"
	"mime"
	"net/http"
	"strconv"

	"pams/internal/apperr"
	"pams/internal/authz"
	"pams/internal/httpx"
	"pams/internal/services"
)

type Reports struct{ Svc *services.ReportService }

const xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// Daily serves GET /reports/daily?date=&groupBy=&format=json|xlsx.
func (h *Reports) Daily(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	h.serve(w, r, services.ReportQuery{Daily: true, Date: q.Get("date"), GroupBy: q.Get("groupBy")})
}

// Range serves GET /reports/range?startDate=&endDate=&groupBy=&format=json|xlsx.
func (h *Reports) Range(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	h.serve(w, r, services.ReportQuery{StartDate: q.Get("startDate"), EndDate: q.Get("endDate"), GroupBy: q.Get("groupBy")})
}

func (h *Reports) serve(w http.ResponseWriter, r *http.Request, rq services.ReportQuery) {
	p := authz.MustFromContext(r.Context())
	switch r.URL.Query().Get("format") {
	case "", "json":
		rep, err := h.Svc.Report(r.Context(), p.OrgID, rq)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, rep)
	case "xlsx":
		f, name, err := h.Svc.Workbook(r.Context(), p, rq)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		defer f.Close()
		// Render fully before sending headers, so a failure is still a
		// proper error response rather than a truncated download.
		var buf bytes.Buffer
		if err := f.Write(&buf); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.Header().Set("Content-Type", xlsxType)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
		w.WriteHeader(http.StatusOK)
		_, _ = buf.WriteTo(w)
	default:
		httpx.Error(w, r, apperr.Invalid(map[string]string{"format": "must be one of: json, xlsx"}))
	}
}

type Dashboard struct{ Svc *services.ReportService }

func (h *Dashboard) Summary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := h.Svc.DashboardSummary(r.Context(), authz.MustFromContext(r.Context()).OrgID, q.Get("range"), q.Get("groupBy"))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Dashboard) Chart(w http.ResponseWriter, r *http.Request) {
	out, err := h.Svc.DashboardChart(r.Context(), authz.MustFromContext(r.Context()).OrgID, r.URL.Query().Get("range"))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
