package hardware

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"periph.io/x/conn/v3/gpio"
	"periph.io/x/conn/v3/gpio/gpioreg"
	"periph.io/x/conn/v3/gpio/gpioutil"
	"periph.io/x/conn/v3/i2c"
	"periph.io/x/conn/v3/i2c/i2creg"
	"periph.io/x/conn/v3/physic"
	"periph.io/x/devices/v3/ep0099"
	"periph.io/x/host/v3"

	"github.com/fremnet/glowcontrol/internal/config"
	"github.com/fremnet/glowcontrol/internal/pisugar3"
	"github.com/fremnet/glowcontrol/internal/state"
)

// Hardware manages the relay board, tamper switch, and battery monitor.
type Hardware struct {
	cfg      *config.Hardware
	bus      i2c.BusCloser
	relay    *ep0099.Dev
	pisugar  *pisugar3.Dev
	tampin   gpio.PinIn
	appstate *state.AppState
}

// New initialises all hardware subsystems and primes AppState with current values.
func New(cfg *config.Hardware, appstate *state.AppState) (*Hardware, error) {
	if _, err := host.Init(); err != nil {
		return nil, fmt.Errorf("host init: %w", err)
	}

	bus, err := i2creg.Open("")
	if err != nil {
		return nil, fmt.Errorf("open i2c bus: %w", err)
	}

	relay, err := ep0099.NewWithOpts(bus, cfg.RelayAddress, &ep0099.Opts{ReadStates: true})
	if err != nil {
		bus.Close()

		return nil, fmt.Errorf("open relay board: %w", err)
	}

	for i := 1; i <= 4; i++ {
		st, err := relay.State(uint8(i))
		if err != nil {
			slog.Warn("failed to read relay state", "relay", i, "error", err)

			continue
		}

		appstate.SetRelay(i, st == ep0099.StateOn)
	}

	h := &Hardware{
		cfg:      cfg,
		bus:      bus,
		relay:    relay,
		appstate: appstate,
	}

	if cfg.PiSugarEnabled {
		h.pisugar = pisugar3.New(bus, cfg.PiSugarAddress)
	}

	tampin, err := setupTamperPin(cfg)
	if err != nil {
		bus.Close()

		return nil, fmt.Errorf("setup tamper pin: %w", err)
	}

	h.tampin = tampin
	appstate.SetTamper(h.readTamper())

	return h, nil
}

// releaseSysfsExport removes a sysfs GPIO export if present, freeing the pin
// for the chardev interface. Sysfs exports persist after the exporting process
// exits, so a previous periph/gpiocdev-based process can leave the pin blocked.
func releaseSysfsExport(pin int) {
	exportedPath := fmt.Sprintf("/sys/class/gpio/gpio%d", pin)
	if _, err := os.Stat(exportedPath); os.IsNotExist(err) {
		return
	}

	unexportPath := "/sys/class/gpio/unexport"
	if err := os.WriteFile(unexportPath, []byte(strconv.Itoa(pin)), 0o644); err != nil {
		slog.Warn("failed to release sysfs GPIO export", "pin", pin, "error", err)
	} else {
		slog.Info("released sysfs GPIO export", "pin", pin)
	}
}

func setupTamperPin(cfg *config.Hardware) (gpio.PinIn, error) {
	releaseSysfsExport(cfg.TamperPin)

	pinIO := gpioreg.ByName(strconv.Itoa(cfg.TamperPin))
	if pinIO == nil {
		return nil, fmt.Errorf("GPIO pin %d not found", cfg.TamperPin)
	}

	// Configure pull-up and attempt hardware edge detection.
	// Regardless of the outcome we always wrap with PollEdge - this matches
	// the proven working configuration and avoids relying on hardware interrupts.
	if err := pinIO.In(gpio.PullUp, gpio.BothEdges); err != nil {
		slog.Warn("hardware edge detection unavailable, continuing with PollEdge", "error", err)
	}

	freq := physic.Frequency(int64(cfg.TamperPollHz) * int64(physic.Hertz))
	pollIO := gpioutil.PollEdge(pinIO, freq)

	if err := pollIO.In(gpio.PullUp, gpio.BothEdges); err != nil {
		return nil, fmt.Errorf("configure PollEdge pin: %w", err)
	}

	debounced, err := gpioutil.Debounce(pollIO, 10*time.Millisecond, 30*time.Millisecond, gpio.BothEdges)
	if err != nil {
		return nil, fmt.Errorf("debounce tamper pin: %w", err)
	}

	pinIn, ok := debounced.(gpio.PinIn)
	if !ok {
		return nil, fmt.Errorf("debounced pin does not implement PinIn")
	}

	return pinIn, nil
}

// SetRelay sets relay n (1-4) and writes confirmed state to AppState.
func (h *Hardware) SetRelay(n int, on bool) error {
	var err error

	if on {
		err = h.relay.On(uint8(n))
	} else {
		err = h.relay.Off(uint8(n))
	}

	if err != nil {
		return fmt.Errorf("set relay %d: %w", n, err)
	}

	st, err := h.relay.State(uint8(n))
	if err != nil {
		return fmt.Errorf("read back relay %d state: %w", n, err)
	}

	h.appstate.SetRelay(n, st == ep0099.StateOn)

	return nil
}

// readTamper reads the tamper pin, applying inversion if configured.
// Default (TamperInvert=false): active-low, GPIO LOW = tampered (normally-closed switch).
// Inverted (TamperInvert=true): active-high, GPIO HIGH = tampered (normally-open switch).
func (h *Hardware) readTamper() bool {
	low := h.tampin.Read() == gpio.Low
	if h.cfg.TamperInvert {
		return !low
	}

	return low
}

// RunTamper monitors the tamper switch until ctx is cancelled.
func (h *Hardware) RunTamper(ctx context.Context) error {
	for {
		if h.tampin.WaitForEdge(100 * time.Millisecond) {
			triggered := h.readTamper()
			h.appstate.SetTamper(triggered)
			slog.Info("tamper state changed", "triggered", triggered)
		}

		if ctx.Err() != nil {
			return nil
		}
	}
}

// RunBattery polls PiSugar3 at the configured interval until ctx is cancelled.
// Returns immediately if PiSugarEnabled is false.
func (h *Hardware) RunBattery(ctx context.Context) error {
	if !h.cfg.PiSugarEnabled {
		<-ctx.Done()

		return nil
	}

	ticker := time.NewTicker(h.cfg.PiSugarPollInterval)
	defer ticker.Stop()

	h.pollBattery()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			h.pollBattery()
		}
	}
}

func (h *Hardware) pollBattery() {
	r, err := h.pisugar.ReadAll()
	if err != nil {
		slog.Error("battery read failed", "error", err)
		h.appstate.SetBattery(state.BatteryState{Available: false})

		return
	}

	h.appstate.SetBattery(state.BatteryState{
		Available:      true,
		Percentage:     r.Percentage,
		Voltage:        r.Voltage,
		Charging:       r.Charging,
		PowerConnected: r.PowerConnected,
		Temperature:    r.Temperature,
	})
}

// Close releases the I2C bus.
func (h *Hardware) Close() error {
	return h.bus.Close()
}
