//go:build noxkb

package input

import "errors"

// Compilación estática sin libxkbcommon: escribir texto por uinput (el
// respaldo de KDE Plasma) no está disponible.
func buildKeymap(layout, variant string) (*keymap, error) {
	return nil, errors.New("soporte de distribución de teclado deshabilitado en esta compilación (noxkb)")
}
