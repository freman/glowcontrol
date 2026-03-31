package state

import "sync"

type RelayState struct {
	On bool
}

type TamperState struct {
	Triggered bool
}

type BatteryState struct {
	Available      bool
	Percentage     int
	Voltage        float64
	Charging       bool
	PowerConnected bool
	Temperature    float64
}

type ChronyState struct {
	Available    bool
	ReferenceID  string
	Stratum      int
	SystemOffset float64 // seconds, positive = fast, negative = slow
	RMSOffset    float64 // seconds
	FrequencyPPM float64 // ppm, positive = fast, negative = slow
	LeapStatus   string
}

// Update is broadcast to all subscribers whenever state changes.
type Update struct {
	Kind  string // "relay", "tamper", "battery", "chrony"
	Relay int    // 1-4, only meaningful when Kind == "relay"
}

// AppState is the single source of truth for all device state.
type AppState struct {
	mu      sync.RWMutex
	relays  [4]RelayState
	tamper  TamperState
	battery BatteryState
	chrony  ChronyState
	subs    []chan Update
}

func New() *AppState {
	return new(AppState)
}

// Subscribe returns a buffered channel that receives Updates on every state change.
func (s *AppState) Subscribe() chan Update {
	ch := make(chan Update, 8)
	s.mu.Lock()
	s.subs = append(s.subs, ch)
	s.mu.Unlock()

	return ch
}

// Unsubscribe removes the channel from the subscriber list and closes it.
func (s *AppState) Unsubscribe(ch chan Update) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i, sub := range s.subs {
		if sub == ch {
			s.subs = append(s.subs[:i], s.subs[i+1:]...)
			close(ch)

			return
		}
	}
}

func (s *AppState) broadcast(u Update) {
	for _, ch := range s.subs {
		select {
		case ch <- u:
		default:
		}
	}
}

// SetRelay sets relay n (1-4) state and broadcasts an update.
func (s *AppState) SetRelay(n int, on bool) {
	s.mu.Lock()
	s.relays[n-1].On = on
	s.mu.Unlock()

	s.broadcast(Update{Kind: "relay", Relay: n})
}

// Relay returns the current state of relay n (1-4).
func (s *AppState) Relay(n int) RelayState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.relays[n-1]
}

// Relays returns a snapshot of all four relay states.
func (s *AppState) Relays() [4]RelayState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.relays
}

// SetTamper sets the tamper triggered flag and broadcasts an update.
func (s *AppState) SetTamper(triggered bool) {
	s.mu.Lock()
	s.tamper.Triggered = triggered
	s.mu.Unlock()

	s.broadcast(Update{Kind: "tamper"})
}

// Tamper returns the current tamper state.
func (s *AppState) Tamper() TamperState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.tamper
}

// SetBattery replaces the battery state and broadcasts an update.
func (s *AppState) SetBattery(b BatteryState) {
	s.mu.Lock()
	s.battery = b
	s.mu.Unlock()

	s.broadcast(Update{Kind: "battery"})
}

// Battery returns the current battery state.
func (s *AppState) Battery() BatteryState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.battery
}

// SetChrony replaces the chrony state and broadcasts an update.
func (s *AppState) SetChrony(c ChronyState) {
	s.mu.Lock()
	s.chrony = c
	s.mu.Unlock()

	s.broadcast(Update{Kind: "chrony"})
}

// Chrony returns the current chrony state.
func (s *AppState) Chrony() ChronyState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.chrony
}
