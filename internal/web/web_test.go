package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/fremnet/glowcontrol/internal/config"
	"github.com/fremnet/glowcontrol/internal/state"
	"github.com/fremnet/glowcontrol/internal/web"
)

// mockHW satisfies web.Hardware for tests.
type mockHW struct {
	lastRelay int
	lastOn    bool
}

func (m *mockHW) SetRelay(n int, on bool) error {
	m.lastRelay = n
	m.lastOn = on

	return nil
}

func newTestServer() (*web.Server, *state.AppState, *mockHW) {
	appstate := state.New()
	hw := new(mockHW)
	srv := web.New(&config.HTTP{Listen: ":0"}, appstate, hw, nil)

	return srv, appstate, hw
}

// echoHandler wires the Server routes into an Echo instance for httptest use.
func echoHandler(srv *web.Server) http.Handler {
	e := echo.New()
	srv.RegisterRoutes(e)

	return e
}

func TestGetState(t *testing.T) {
	srv, _, _ := newTestServer()
	h := echoHandler(srv)

	req := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}

	if _, ok := body["relays"]; !ok {
		t.Error("response missing 'relays' field")
	}
}

func TestPostRelayValid(t *testing.T) {
	srv, appstate, hw := newTestServer()
	h := echoHandler(srv)

	// Prime state
	appstate.SetRelay(1, false)

	req := httptest.NewRequest(http.MethodPost, "/api/relay/1",
		strings.NewReader(`{"on":true}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	if hw.lastRelay != 1 || !hw.lastOn {
		t.Errorf("SetRelay called with (%d, %v), want (1, true)", hw.lastRelay, hw.lastOn)
	}
}

func TestPostRelayOutOfRange(t *testing.T) {
	srv, _, _ := newTestServer()
	h := echoHandler(srv)

	req := httptest.NewRequest(http.MethodPost, "/api/relay/5",
		strings.NewReader(`{"on":true}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestPostRelayInvalidParam(t *testing.T) {
	srv, _, _ := newTestServer()
	h := echoHandler(srv)

	req := httptest.NewRequest(http.MethodPost, "/api/relay/foo",
		strings.NewReader(`{"on":true}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
