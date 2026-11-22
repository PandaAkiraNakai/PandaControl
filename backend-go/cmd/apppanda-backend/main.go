// Comando apppanda-backend: servidor HTTP + SSE con las métricas y acciones
// del PC para la app Android Panda Control. Reemplazo directo del daemon
// Python (misma config, mismas rutas, mismo JSON).
package main

import (
	"fmt"
	"os"

	"apppanda/internal/daemon"
)

func main() {
	if err := daemon.Main(); err != nil {
		fmt.Fprintf(os.Stderr, "apppanda-backend: %v\n", err)
		os.Exit(1)
	}
}
