package mock

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

var (
	ErrServiceNotFound = errors.New("service not found")
	ErrStateNotFound   = errors.New("state not found")
)

type StateConfig struct {
	StatusCode int               `json:"statusCode"`
	Headers    map[string]string `json:"headers"`
	Body       json.RawMessage   `json:"body"`
}

type ServiceConfig struct {
	States       map[string]StateConfig `json:"states"`
	DefaultState string                 `json:"default_state"`
	WebhookURL   string                 `json:"webhook_url"`
}

type ServiceState struct {
	Config       ServiceConfig
	CurrentState string
}

type Manager struct {
	mu       sync.RWMutex
	services map[string]*ServiceState
	client   *http.Client
}

func NewManager() *Manager {
	return &Manager{
		services: make(map[string]*ServiceState),
		client:   &http.Client{Timeout: 5 * time.Second},
	}
}

func (m *Manager) UpsertService(service string, config ServiceConfig) error {
	if len(config.States) == 0 {
		return fmt.Errorf("no states provided")
	}

	for name, state := range config.States {
		if state.StatusCode == 0 {
			state.StatusCode = http.StatusOK
		}
		if state.Headers == nil {
			state.Headers = map[string]string{"Content-Type": "application/json"}
		}
		config.States[name] = state
	}

	if config.DefaultState == "" {
		for name := range config.States {
			config.DefaultState = name
			break
		}
	}

	if _, ok := config.States[config.DefaultState]; !ok {
		return fmt.Errorf("default state %q not defined", config.DefaultState)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	existing, ok := m.services[service]
	if ok {
		existing.Config = config
		if _, ok := config.States[existing.CurrentState]; !ok {
			existing.CurrentState = config.DefaultState
		}
		return nil
	}

	m.services[service] = &ServiceState{Config: config, CurrentState: config.DefaultState}
	return nil
}

func (m *Manager) SetState(service, state string) (ServiceConfig, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	svc, ok := m.services[service]
	if !ok {
		return ServiceConfig{}, "", ErrServiceNotFound
	}
	if _, ok := svc.Config.States[state]; !ok {
		return ServiceConfig{}, "", ErrStateNotFound
	}

	previous := svc.CurrentState
	svc.CurrentState = state
	return svc.Config, previous, nil
}

func (m *Manager) GetResponse(service string) (StateConfig, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	svc, ok := m.services[service]
	if !ok {
		return StateConfig{}, "", ErrServiceNotFound
	}

	state, ok := svc.Config.States[svc.CurrentState]
	if !ok {
		return StateConfig{}, svc.CurrentState, ErrStateNotFound
	}

	return state, svc.CurrentState, nil
}

func (m *Manager) GetServiceState(service string) (*ServiceState, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	svc, ok := m.services[service]
	if !ok {
		return nil, false
	}

	copyStates := make(map[string]StateConfig, len(svc.Config.States))
	for name, state := range svc.Config.States {
		copyStates[name] = state
	}

	clone := &ServiceState{
		Config: ServiceConfig{
			States:       copyStates,
			DefaultState: svc.Config.DefaultState,
			WebhookURL:   svc.Config.WebhookURL,
		},
		CurrentState: svc.CurrentState,
	}

	return clone, true
}

func (m *Manager) SendWebhook(url, service, state string) error {
	if url == "" {
		return nil
	}

	payload := map[string]string{
		"service": service,
		"state":   state,
	}

	buffer, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(buffer))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("webhook responded with status %s", resp.Status)
	}

	return nil
}
