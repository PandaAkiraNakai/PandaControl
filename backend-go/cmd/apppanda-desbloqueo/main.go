// Comando apppanda-desbloqueo: inicia la sesión gráfica desde la pantalla de
// login de Plasma Login (lo lanza apppanda-desbloqueo.service como root).
package main

import (
	"os"

	"apppanda/internal/desbloqueo"
)

func main() {
	os.Exit(desbloqueo.Run(os.Args[1:], os.Stdout))
}
