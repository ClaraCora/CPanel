package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleAccountStatement(w http.ResponseWriter, r *http.Request) {
	query := parseListQuery(r, "day", map[string]bool{"day": true})
	statement, err := s.store.AccountStatement(r.Context(), chi.URLParam(r, "id"), query.Page)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeData(w, r, http.StatusOK, statement)
}

func (s *Server) handleEntitlementImpact(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := s.store.EntitlementImpact(r.Context(), kind, chi.URLParam(r, "id"))
		if err != nil {
			writeStoreError(w, r, err)
			return
		}
		writeData(w, r, http.StatusOK, items)
	}
}

func (s *Server) handleMachineUpgradeHistory(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.MachineUpgradeHistory(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeData(w, r, http.StatusOK, items)
}
