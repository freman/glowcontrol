package chrony

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/fremnet/glowcontrol/internal/state"
)

// Reading holds the parsed output of chronyc tracking.
type Reading struct {
	ReferenceID  string
	Stratum      int
	SystemOffset float64 // seconds, positive = fast, negative = slow
	RMSOffset    float64 // seconds
	FrequencyPPM float64 // ppm, positive = fast, negative = slow
	LeapStatus   string
}

// Read executes chronyc tracking and returns the parsed result.
func Read(ctx context.Context) (*Reading, error) {
	out, err := exec.CommandContext(ctx, "chronyc", "tracking").Output()
	if err != nil {
		return nil, fmt.Errorf("chronyc tracking: %w", err)
	}

	return parse(string(out))
}

// Run polls chronyc at the given interval, updating appstate until ctx is cancelled.
func Run(ctx context.Context, interval time.Duration, appstate *state.AppState) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	poll(ctx, appstate)

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			poll(ctx, appstate)
		}
	}
}

func poll(ctx context.Context, appstate *state.AppState) {
	r, err := Read(ctx)
	if err != nil {
		slog.Error("chrony read failed", "error", err)
		appstate.SetChrony(state.ChronyState{Available: false})

		return
	}

	appstate.SetChrony(state.ChronyState{
		Available:    true,
		ReferenceID:  r.ReferenceID,
		Stratum:      r.Stratum,
		SystemOffset: r.SystemOffset,
		RMSOffset:    r.RMSOffset,
		FrequencyPPM: r.FrequencyPPM,
		LeapStatus:   r.LeapStatus,
	})
}

func parse(output string) (*Reading, error) {
	r := new(Reading)

	for _, line := range strings.Split(output, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}

		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)

		switch key {
		case "Reference ID":
			if i := strings.Index(val, "("); i >= 0 {
				r.ReferenceID = strings.TrimSuffix(val[i+1:], ")")
			} else {
				r.ReferenceID = val
			}
		case "Stratum":
			r.Stratum, _ = strconv.Atoi(val)
		case "System time":
			r.SystemOffset = parseSignedField(val)
		case "RMS offset":
			fields := strings.Fields(val)
			if len(fields) > 0 {
				r.RMSOffset, _ = strconv.ParseFloat(fields[0], 64)
			}
		case "Frequency":
			r.FrequencyPPM = parseSignedField(val)
		case "Leap status":
			r.LeapStatus = val
		}
	}

	return r, nil
}

// parseSignedField extracts a float from strings like:
//
//	"0.000000123 seconds fast of NTP time" -> +0.000000123
//	"0.000000123 seconds slow of NTP time" -> -0.000000123
//	"1.234 ppm slow"                       -> -1.234
func parseSignedField(s string) float64 {
	fields := strings.Fields(s)
	if len(fields) < 1 {
		return 0
	}

	v, _ := strconv.ParseFloat(fields[0], 64)

	for _, f := range fields {
		if f == "slow" {
			return -v
		}
	}

	return v
}
