package server

import (
	"encoding/json"
	"net/http"

	"github.com/anchormock/server/internal/httpx"
)

// registerControl mounts the out-of-band control API used by tests and the
// dashboard to steer the mock: list and switch scenarios, and nudge a
// transaction one step along its flow.
func (s *Server) registerControl(mux *http.ServeMux) {
	mux.HandleFunc("GET /control/scenarios", s.listScenarios)
	mux.HandleFunc("GET /control/scenario", s.activeScenario)
	mux.HandleFunc("PUT /control/scenario", s.setScenario)
	mux.HandleFunc("POST /control/transactions/{id}/advance", s.advanceTransaction)
}

func (s *Server) listScenarios(w http.ResponseWriter, _ *http.Request) {
	type item struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	names := s.scenarios.Names()
	items := make([]item, 0, len(names))
	for _, n := range names {
		sc, _ := s.scenarios.Get(n)
		items = append(items, item{Name: sc.Name, Description: sc.Description})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"active":    s.scenarios.Active().Name,
		"scenarios": items,
	})
}

func (s *Server) activeScenario(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.scenarios.Active())
}

func (s *Server) setScenario(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
		httpx.WriteError(w, http.StatusBadRequest, "expected JSON body {\"name\": \"...\"}")
		return
	}
	if err := s.scenarios.Activate(body.Name); err != nil {
		httpx.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"active": body.Name})
}

func (s *Server) advanceTransaction(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, ok := s.store.Advance(id)
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "transaction not found")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"id":       t.ID,
		"status":   t.Status(),
		"terminal": t.Terminal(),
	})
}
