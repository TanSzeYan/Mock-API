package httpserver

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"mockapi/internal/mock"
)

type Server struct {
	manager *mock.Manager
	router  *chi.Mux
}

type stateRequest struct {
	State string `json:"state"`
}

type errorResponse struct {
	Error string `json:"error"`
}

type validateResponse struct {
	Service         string   `json:"service"`
	CurrentState    string   `json:"current_state"`
	DefaultState    string   `json:"default_state"`
	AvailableStates []string `json:"available_states"`
	WebhookURL      string   `json:"webhook_url"`
	Configured      bool     `json:"configured"`
}

func New(manager *mock.Manager) *Server {
	s := &Server{
		manager: manager,
		router:  chi.NewRouter(),
	}

	s.router.Use(middleware.RequestID)
	s.router.Use(middleware.RealIP)
	s.router.Use(middleware.Recoverer)
	s.router.Use(middleware.Logger)

	s.routes()
	return s
}

func (s *Server) routes() {
	s.router.Put("/mock/{service}", s.handleUpsertService)
	s.router.Post("/mock/{service}/state", s.handleSetState)
	s.router.Get("/mock/{service}", s.handleGetMockResponse)
	s.router.Get("/validate/{service}", s.handleValidateService)
}

func (s *Server) Handler() http.Handler {
	return s.router
}

func (s *Server) handleUpsertService(w http.ResponseWriter, r *http.Request) {
	service := chi.URLParam(r, "service")

	var config mock.ServiceConfig
	if err := json.NewDecoder(r.Body).Decode(&config); err != nil {
		respondJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON body"})
		return
	}

	if err := s.manager.UpsertService(service, config); err != nil {
		respondJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}

	respondJSON(w, http.StatusCreated, map[string]string{"service": service, "current_state": config.DefaultState})
}

func (s *Server) handleSetState(w http.ResponseWriter, r *http.Request) {
	service := chi.URLParam(r, "service")

	var req stateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.State == "" {
		respondJSON(w, http.StatusBadRequest, errorResponse{Error: "state is required"})
		return
	}

	config, previous, err := s.manager.SetState(service, req.State)
	if err != nil {
		status := http.StatusInternalServerError
		switch err {
		case mock.ErrServiceNotFound:
			status = http.StatusNotFound
		case mock.ErrStateNotFound:
			status = http.StatusBadRequest
		}
		respondJSON(w, status, errorResponse{Error: err.Error()})
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{"service": service, "previous": previous, "current": req.State})

	if previous != req.State {
		go func(url string) {
			if err := s.manager.SendWebhook(url, service, req.State); err != nil {
				log.Printf("webhook error for service %s: %v", service, err)
			}
		}(config.WebhookURL)
	}
}

func (s *Server) handleGetMockResponse(w http.ResponseWriter, r *http.Request) {
	service := chi.URLParam(r, "service")

	state, _, err := s.manager.GetResponse(service)
	if err != nil {
		status := http.StatusInternalServerError
		switch err {
		case mock.ErrServiceNotFound:
			status = http.StatusNotFound
		case mock.ErrStateNotFound:
			status = http.StatusBadGateway
		}
		respondJSON(w, status, errorResponse{Error: err.Error()})
		return
	}

	for key, value := range state.Headers {
		w.Header().Set(key, value)
	}
	w.WriteHeader(state.StatusCode)
	if len(state.Body) > 0 {
		if _, err := w.Write(state.Body); err != nil {
			log.Printf("failed to write response body for service %s: %v", service, err)
		}
	}
}

func (s *Server) handleValidateService(w http.ResponseWriter, r *http.Request) {
	service := chi.URLParam(r, "service")

	svc, ok := s.manager.GetServiceState(service)
	if !ok {
		respondJSON(w, http.StatusNotFound, errorResponse{Error: "service not configured"})
		return
	}

	states := make([]string, 0, len(svc.Config.States))
	for name := range svc.Config.States {
		states = append(states, name)
	}

	resp := validateResponse{
		Service:         service,
		CurrentState:    svc.CurrentState,
		DefaultState:    svc.Config.DefaultState,
		AvailableStates: states,
		WebhookURL:      svc.Config.WebhookURL,
		Configured:      true,
	}

	respondJSON(w, http.StatusOK, resp)
}

func respondJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("failed to encode JSON response: %v", err)
	}
}
