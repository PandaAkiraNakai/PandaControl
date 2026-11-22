package sudobroker

import (
	"strings"
	"testing"
	"time"
)

func TestRIDComoUUID4(t *testing.T) {
	rid := newRID()
	if len(rid) != 16 || rid[12] != '4' || strings.Trim(rid, "0123456789abcdef") != "" {
		t.Fatalf("rid %q", rid)
	}
}

func TestDecisionDespiertaAlQueEspera(t *testing.T) {
	b := New()
	rid := b.NewRequest(strings.Repeat("p", 300), "cmd")
	if e, _ := b.Get(rid); len(e.Prompt) != 200 || e.Status != "pending" {
		t.Fatal("prompt debería recortarse a 200")
	}
	if len(b.PendingList()) != 1 {
		t.Fatal("debería haber un pendiente")
	}
	go func() { time.Sleep(100 * time.Millisecond); b.Decide(rid, true) }()
	t0 := time.Now()
	e, ok := b.WaitForDecision(rid, 5*time.Second)
	if !ok || e.Status != "approved" || time.Since(t0) > 2*time.Second || e.DecidedAt == 0 {
		t.Fatalf("%+v %v", e, ok)
	}
	if b.Decide(rid, false) {
		t.Fatal("no debería poder decidirse dos veces")
	}
	if len(b.PendingList()) != 0 {
		t.Fatal("ya no hay pendientes")
	}
}

func TestTimeoutMarcaExpired(t *testing.T) {
	b := New()
	rid := b.NewRequest("p", "c")
	e, ok := b.WaitForDecision(rid, 200*time.Millisecond)
	if !ok || e.Status != "expired" {
		t.Fatalf("%+v", e)
	}
	if _, ok := b.WaitForDecision("nada", time.Second); ok {
		t.Fatal("rid inexistente")
	}
	if b.Decide(rid, true) {
		t.Fatal("un expired no se puede aprobar")
	}
}

func TestCleanupExpired(t *testing.T) {
	b := New()
	rid := b.NewRequest("p", "c")
	b.pending[rid].RequestedAt -= 400
	b.NewRequest("q", "d")
	if n := b.CleanupExpired(300 * time.Second); n != 1 || len(b.PendingList()) != 1 {
		t.Fatalf("n=%d", n)
	}
}
