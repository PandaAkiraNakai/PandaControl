package colmena

import (
	"os"
	"testing"
	"time"
)

// Solo corre si COLMENA_REAL=1: lee el daemon verdadero de este equipo.
func TestDaemonReal(t *testing.T) {
	if os.Getenv("COLMENA_REAL") != "1" {
		t.Skip("COLMENA_REAL no está activo")
	}
	r, err := Leer(RutaSocket(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", r)
}
