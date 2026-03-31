package web

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/freman/sse"
	"github.com/labstack/echo/v5"

	"github.com/fremnet/glowcontrol/internal/config"
	"github.com/fremnet/glowcontrol/internal/state"
)

//go:embed ui/index.html
var uiFS embed.FS

// Hardware is the minimal interface the web server needs to drive relays.
type Hardware interface {
	SetRelay(n int, on bool) error
}

// Server serves the HTTP dashboard and API.
type Server struct {
	cfg         *config.HTTP
	appstate    *state.AppState
	hw          Hardware
	relayLabels [4]string
}

// New creates a Server. Call Run to start listening.
// relayLabels provides optional display names for relays 1-4; empty strings use the default "Relay N" label.
func New(cfg *config.HTTP, appstate *state.AppState, hw Hardware, relayLabels []string) *Server {
	s := &Server{cfg: cfg, appstate: appstate, hw: hw}

	for i := 0; i < 4 && i < len(relayLabels); i++ {
		s.relayLabels[i] = relayLabels[i]
	}

	return s
}

// Run starts the HTTP server and blocks until ctx is cancelled.
// Returns immediately (waiting on ctx) when HTTP.Listen is empty.
func (s *Server) Run(ctx context.Context) error {
	if s.cfg.Listen == "" {
		<-ctx.Done()

		return nil
	}

	stream := sse.New(sse.WithOnConnect(func(em sse.Emitter) {
		em.Emit(s.buildSnapshot(), sse.WithName("sync"))
	}))

	go s.fanOutToSSE(ctx, stream)

	e := echo.New()
	s.RegisterRoutes(e)
	e.GET("/events", func(c *echo.Context) error {
		stream.ServeHTTP(c.Response(), c.Request())

		return nil
	})

	srv := &http.Server{
		Addr:    s.cfg.Listen,
		Handler: e,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := srv.Shutdown(shutdownCtx); err != nil {
			slog.Error("web server shutdown error", "error", err)
		}
	}()

	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("web server: %w", err)
	}

	return nil
}

// RegisterRoutes registers all non-SSE routes onto e. Exposed for testing.
func (s *Server) RegisterRoutes(e *echo.Echo) {
	e.GET("/", s.handleIndex)
	e.GET("/api/state", s.handleState)
	e.GET("/api/relay/:n", s.handleGetRelay)
	e.POST("/api/relay/:n", s.handleSetRelay)
	e.POST("/api/tamper/reset", s.handleTamperReset)
}

func (s *Server) handleTamperReset(c *echo.Context) error {
	s.appstate.SetTamper(false)

	return c.JSON(http.StatusOK, tamperEntry{Triggered: false})
}

func (s *Server) fanOutToSSE(ctx context.Context, stream *sse.EventStream) {
	sub := s.appstate.Subscribe()
	defer s.appstate.Unsubscribe(sub)

	for {
		select {
		case <-ctx.Done():
			stream.Shutdown()

			return

		case u, ok := <-sub:
			if !ok {
				return
			}

			s.emitUpdate(stream, u)
		}
	}
}

func (s *Server) handleIndex(c *echo.Context) error {
	f, err := uiFS.Open("ui/index.html")
	if err != nil {
		return echo.ErrInternalServerError
	}

	defer f.Close()

	return c.Stream(http.StatusOK, "text/html; charset=utf-8", f)
}

func (s *Server) handleState(c *echo.Context) error {
	return c.JSON(http.StatusOK, s.buildSnapshot())
}

func (s *Server) handleGetRelay(c *echo.Context) error {
	n, err := parseRelayN(c.Param("n"))
	if err != nil {
		return echo.ErrBadRequest
	}

	return c.JSON(http.StatusOK, s.relayResponse(n, s.appstate.Relay(n).On))
}

func (s *Server) handleSetRelay(c *echo.Context) error {
	n, err := parseRelayN(c.Param("n"))
	if err != nil {
		return echo.ErrBadRequest
	}

	var body struct {
		On bool `json:"on"`
	}

	if err := c.Bind(&body); err != nil {
		return echo.ErrBadRequest
	}

	if err := s.hw.SetRelay(n, body.On); err != nil {
		slog.Error("set relay failed", "relay", n, "error", err)

		return echo.ErrInternalServerError
	}

	return c.JSON(http.StatusOK, s.relayResponse(n, s.appstate.Relay(n).On))
}

func (s *Server) emitUpdate(stream *sse.EventStream, u state.Update) {
	var payload any

	switch u.Kind {
	case "relay":
		rel := s.appstate.Relay(u.Relay)
		payload = map[string]any{
			"type":  "relay",
			"relay": u.Relay,
			"on":    rel.On,
		}
	case "tamper":
		t := s.appstate.Tamper()
		payload = map[string]any{
			"type":      "tamper",
			"triggered": t.Triggered,
		}
	case "battery":
		bat := s.appstate.Battery()
		payload = map[string]any{
			"type":            "battery",
			"available":       bat.Available,
			"percentage":      bat.Percentage,
			"voltage":         bat.Voltage,
			"charging":        bat.Charging,
			"power_connected": bat.PowerConnected,
			"temperature":     bat.Temperature,
		}
	case "chrony":
		ch := s.appstate.Chrony()
		entry := buildChronyEntry(ch)
		payload = map[string]any{
			"type":    "chrony",
			"chrony":  entry,
		}
	default:
		return
	}

	stream.Emit(payload, sse.WithName("state"))
}

// stateSnapshot is the shape of /api/state and the SSE sync event.
type stateSnapshot struct {
	Relays  []relayEntry `json:"relays"`
	Tamper  tamperEntry  `json:"tamper"`
	Battery batteryEntry `json:"battery"`
	Chrony  chronyEntry  `json:"chrony"`
}

type relayEntry struct {
	Index int    `json:"index"`
	On    bool   `json:"on"`
	Label string `json:"label,omitempty"`
}

type tamperEntry struct {
	Triggered bool `json:"triggered"`
}

type batteryEntry struct {
	Available      bool    `json:"available"`
	Percentage     int     `json:"percentage"`
	Voltage        float64 `json:"voltage"`
	Charging       bool    `json:"charging"`
	PowerConnected bool    `json:"power_connected"`
	Temperature    float64 `json:"temperature"`
}

type chronyEntry struct {
	Available    bool    `json:"available"`
	ReferenceID  string  `json:"reference_id,omitempty"`
	Stratum      int     `json:"stratum,omitempty"`
	SystemOffset float64 `json:"system_offset,omitempty"` // seconds
	RMSOffset    float64 `json:"rms_offset,omitempty"`    // seconds
	FrequencyPPM float64 `json:"frequency_ppm,omitempty"` // ppm
	LeapStatus   string  `json:"leap_status,omitempty"`
}

func (s *Server) buildSnapshot() stateSnapshot {
	relays := s.appstate.Relays()
	entries := make([]relayEntry, 4)

	for i := range entries {
		entries[i] = relayEntry{Index: i + 1, On: relays[i].On, Label: s.relayLabels[i]}
	}

	t := s.appstate.Tamper()
	bat := s.appstate.Battery()
	ch := s.appstate.Chrony()

	return stateSnapshot{
		Relays: entries,
		Tamper: tamperEntry{Triggered: t.Triggered},
		Battery: batteryEntry{
			Available:      bat.Available,
			Percentage:     bat.Percentage,
			Voltage:        bat.Voltage,
			Charging:       bat.Charging,
			PowerConnected: bat.PowerConnected,
			Temperature:    bat.Temperature,
		},
		Chrony: buildChronyEntry(ch),
	}
}

func buildChronyEntry(ch state.ChronyState) chronyEntry {
	return chronyEntry{
		Available:    ch.Available,
		ReferenceID:  ch.ReferenceID,
		Stratum:      ch.Stratum,
		SystemOffset: ch.SystemOffset,
		RMSOffset:    ch.RMSOffset,
		FrequencyPPM: ch.FrequencyPPM,
		LeapStatus:   ch.LeapStatus,
	}
}

func parseRelayN(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 4 {
		return 0, fmt.Errorf("invalid relay index: %q", s)
	}

	return n, nil
}

func (s *Server) relayResponse(n int, on bool) relayEntry {
	return relayEntry{Index: n, On: on, Label: s.relayLabels[n-1]}
}
