// Comando sudo-app-askpass: SUDO_ASKPASS que pide aprobación a la app Panda
// Control (ver internal/askpass para el protocolo con el backend).
package main

import (
	"os"

	"apppanda/internal/askpass"
)

func main() {
	askpass.Main(os.Args)
}
