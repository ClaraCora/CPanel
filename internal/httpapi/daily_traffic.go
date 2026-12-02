package httpapi

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func validTrafficDate(day string) bool {
	date, err := time.Parse(time.DateOnly, day)
	return err == nil && date.Year() >= 1 && date.Format(time.DateOnly) == day
}

func (s *Server) handleDailyTrafficWeek(w http.ResponseWriter, r *http.Request) {
	day := r.URL.Query().Get("end_day")
	if !validTrafficDate(day) {
		writeError(w, r, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "流量日期无效", nil)
		return
	}
	samples, err := s.store.DailyTrafficWeek(r.Context(), day)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeData(w, r, http.StatusOK, samples)
}

func (s *Server) handleDailyTrafficBreakdown(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	day, dimension, parent := query.Get("day"), query.Get("dimension"), query.Get("parent")
	if !validTrafficDate(day) {
		writeError(w, r, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "流量日期无效", nil)
		return
	}
	if dimension != "user" && dimension != "node" {
		writeError(w, r, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "流量分组无效", nil)
		return
	}
	if len(parent) > 256 || strings.ContainsRune(parent, 0) || !utf8.ValidString(parent) {
		writeError(w, r, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "流量明细 ID 无效", nil)
		return
	}
	page := parseListQuery(r, "", nil)
	detailPage := 1
	if query.Has("detail_page") {
		if parsed, err := strconv.ParseInt(query.Get("detail_page"), 10, 32); err != nil || parsed < 1 {
			writeError(w, r, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "流量明细页码无效", nil)
			return
		} else {
			detailPage = int(parsed)
		}
	}
	if page.Page > math.MaxInt32 {
		writeError(w, r, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "流量明细页码无效", nil)
		return
	}
	value, err := s.store.DailyTrafficBreakdown(r.Context(), day, dimension, parent, page.Page, page.PageSize, detailPage)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeData(w, r, http.StatusOK, value)
}
