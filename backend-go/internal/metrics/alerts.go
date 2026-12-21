package metrics

import (
	"sync"
	"time"

	"apppanda/internal/config"
)

type alertState struct {
	armed        bool
	lastFired    float64
	snoozedUntil float64
}

// Alerts evalúa umbrales con histéresis y cooldown: devuelve true cuando hay
// que disparar (transición desde "armado" cruzando `hi`).
type Alerts struct {
	cfg   *config.Map
	mu    sync.Mutex
	state map[string]*alertState
	// now se puede reemplazar en tests.
	now func() float64
}

// NewAlerts crea el evaluador para las claves de DEFAULT_ALERTS.
func NewAlerts(cfg *config.Map) *Alerts {
	a := &Alerts{cfg: cfg, state: map[string]*alertState{},
		now: func() float64 { return float64(time.Now().UnixNano()) / 1e9 }}
	for _, d := range config.DefaultAlerts {
		a.state[d.Key] = &alertState{armed: true}
	}
	return a
}

// Snooze silencia una alerta durante seconds.
func (a *Alerts) Snooze(key string, seconds int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if st, ok := a.state[key]; ok {
		st.snoozedUntil = a.now() + float64(seconds)
	}
}

// Evaluate devuelve true si la alerta key debe dispararse con value.
func (a *Alerts) Evaluate(key string, value float64) bool {
	return a.EvaluateInGame(key, value, false)
}

// EvaluateInGame es Evaluate con un juego abierto o no: mientras se juega, el
// umbral es [alerts.<key>] hi_juego si está definido (una GPU al 99 % es lo
// normal; un valor inalcanzable como 101 silencia la alerta).
func (a *Alerts) EvaluateInGame(key string, value float64, inGame bool) bool {
	st, ok := a.state[key]
	if !ok {
		return false
	}
	th := a.cfg.Sub("alerts").Sub(key)
	hi := th.Float("hi", 0)
	if inGame {
		hi = th.Float("hi_juego", hi)
	}
	lo := th.Float("lo", 0)
	cooldown := th.Float("cooldown_s", 600)
	now := a.now()
	a.mu.Lock()
	defer a.mu.Unlock()
	if now < st.snoozedUntil {
		if value <= lo {
			st.armed = true
		}
		return false
	}
	if st.armed && value >= hi {
		if now-st.lastFired >= cooldown {
			st.lastFired = now
			st.armed = false
			return true
		}
	} else if !st.armed && value <= lo {
		st.armed = true
	}
	return false
}
