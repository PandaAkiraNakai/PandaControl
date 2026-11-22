// Package sudobroker es el port de sudo_broker.py: la cola en memoria de
// pedidos de sudo que se aprueban desde la app.
//
// Flujo (idéntico al de Python, ver también cmd/sudo-app-askpass):
//  1. sudo invoca sudo-app-askpass (SUDO_ASKPASS), que hace
//     POST /api/v1/sudo/request con {prompt, command}.
//  2. El broker registra el pedido, le asigna un rid y el servidor publica el
//     evento SSE "sudo_request" a todos los suscriptores.
//  3. La app aprueba o rechaza con POST /api/v1/sudo/{rid}/decision.
//  4. El askpass hace long-poll a GET /api/v1/sudo/{rid}/wait?timeout=N.
//  5. approved → imprime la contraseña; denied → exit 1; expired → fallback.
package sudobroker

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

// Entry es un pedido de sudo.
type Entry struct {
	RID         string
	Prompt      string
	Command     string
	Status      string // pending | approved | denied | expired
	RequestedAt float64
	DecidedAt   float64
}

// Obj lo devuelve como dict (mismo orden de claves que Python).
func (e Entry) Obj() *pyjson.Obj {
	return pyjson.New("rid", e.RID, "prompt", e.Prompt, "command", e.Command,
		"status", e.Status, "requested_at", e.RequestedAt, "decided_at", e.DecidedAt)
}

// Broker es la cola de pedidos pendientes. Seguro entre goroutines.
type Broker struct {
	mu      sync.Mutex
	pending map[string]*Entry
	order   []string // orden de inserción (los dict de Python lo conservan)
	changed chan struct{}
}

// New crea un broker vacío.
func New() *Broker {
	return &Broker{pending: map[string]*Entry{}, changed: make(chan struct{})}
}

func now() float64 { return float64(time.Now().UnixNano()) / 1e9 }

// newRID replica uuid.uuid4().hex[:16].
func newRID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40 // versión 4
	b[8] = (b[8] & 0x3f) | 0x80 // variante RFC 4122
	return hex.EncodeToString(b[:])[:16]
}

// NewRequest registra un pedido y devuelve su rid.
func (b *Broker) NewRequest(prompt, command string) string {
	rid := newRID()
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, dup := b.pending[rid]; !dup {
		b.order = append(b.order, rid)
	}
	b.pending[rid] = &Entry{
		RID:         rid,
		Prompt:      py.Trunc(prompt, 200),
		Command:     py.Trunc(command, 500),
		Status:      "pending",
		RequestedAt: now(),
	}
	return rid
}

// Get devuelve una copia del pedido.
func (b *Broker) Get(rid string) (Entry, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.pending[rid]
	if !ok {
		return Entry{}, false
	}
	return *e, true
}

// Decide aplica la decisión; false si el rid no existe o ya estaba decidido.
func (b *Broker) Decide(rid string, approved bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.pending[rid]
	if !ok || e.Status != "pending" {
		return false
	}
	if approved {
		e.Status = "approved"
	} else {
		e.Status = "denied"
	}
	e.DecidedAt = now()
	close(b.changed) // notify_all
	b.changed = make(chan struct{})
	return true
}

// WaitForDecision bloquea hasta que haya decisión o venza timeout (en cuyo
// caso marca el pedido como expired). ok=false si el rid no existe.
func (b *Broker) WaitForDecision(rid string, timeout time.Duration) (Entry, bool) {
	deadline := time.Now().Add(timeout)
	b.mu.Lock()
	for {
		e, ok := b.pending[rid]
		if !ok {
			b.mu.Unlock()
			return Entry{}, false
		}
		if e.Status != "pending" {
			cp := *e
			b.mu.Unlock()
			return cp, true
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			e.Status = "expired"
			e.DecidedAt = now()
			cp := *e
			b.mu.Unlock()
			return cp, true
		}
		if remaining > 5*time.Second {
			remaining = 5 * time.Second
		}
		ch := b.changed
		b.mu.Unlock()
		t := time.NewTimer(remaining)
		select {
		case <-ch:
		case <-t.C:
		}
		t.Stop()
		b.mu.Lock()
	}
}

// CleanupExpired borra pedidos más viejos que maxAge (como en Python, el
// daemon no lo llama nunca; queda disponible).
func (b *Broker) CleanupExpired(maxAge time.Duration) int {
	n := now()
	b.mu.Lock()
	defer b.mu.Unlock()
	removed := 0
	keep := b.order[:0]
	for _, rid := range b.order {
		e := b.pending[rid]
		if n-e.RequestedAt > maxAge.Seconds() {
			delete(b.pending, rid)
			removed++
			continue
		}
		keep = append(keep, rid)
	}
	b.order = keep
	return removed
}

// PendingList devuelve los pedidos pendientes en orden de llegada.
func (b *Broker) PendingList() []Entry {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []Entry
	for _, rid := range b.order {
		if e := b.pending[rid]; e.Status == "pending" {
			out = append(out, *e)
		}
	}
	return out
}
