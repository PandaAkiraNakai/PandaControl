//go:build !noxkb

package input

import (
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Acceso a libxkbcommon sin cgo (purego): el binario sigue compilando con
// CGO_ENABLED=0, y la biblioteca solo se abre la primera vez que hace falta
// escribir texto por uinput (KDE Plasma). Compila con -tags noxkb para un
// binario totalmente estático sin esta función.

type xkbRuleNames struct {
	rules, model, layout, variant, options uintptr
}

type xkbLib struct {
	contextNew        func(flags int32) uintptr
	contextUnref      func(ctx uintptr)
	keymapNewFromName func(ctx uintptr, names *xkbRuleNames, flags int32) uintptr
	keymapUnref       func(km uintptr)
	minKeycode        func(km uintptr) uint32
	maxKeycode        func(km uintptr) uint32
	numLevelsForKey   func(km uintptr, kc, layout uint32) uint32
	symsByLevel       func(km uintptr, kc, layout, level uint32, syms **uint32) int32
	modsForLevel      func(km uintptr, kc, layout, level uint32, masks *uint32, size uintptr) uintptr
	modGetIndex       func(km uintptr, name string) uint32
	keysymToUTF32     func(sym uint32) uint32
}

var (
	xkbOnce sync.Once
	xkb     *xkbLib
	xkbErr  error
)

func loadXKB() (*xkbLib, error) {
	xkbOnce.Do(func() {
		var h uintptr
		var err error
		for _, name := range []string{"libxkbcommon.so.0", "libxkbcommon.so"} {
			h, err = purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err == nil {
				break
			}
		}
		if err != nil {
			xkbErr = err
			return
		}
		l := &xkbLib{}
		defer func() {
			// RegisterLibFunc entra en pánico si falta un símbolo (libxkbcommon
			// anterior a 1.0 no tiene xkb_keymap_key_get_mods_for_level).
			if r := recover(); r != nil {
				xkbErr = fmt.Errorf("%v", r)
				xkb = nil
			}
		}()
		purego.RegisterLibFunc(&l.contextNew, h, "xkb_context_new")
		purego.RegisterLibFunc(&l.contextUnref, h, "xkb_context_unref")
		purego.RegisterLibFunc(&l.keymapNewFromName, h, "xkb_keymap_new_from_names")
		purego.RegisterLibFunc(&l.keymapUnref, h, "xkb_keymap_unref")
		purego.RegisterLibFunc(&l.minKeycode, h, "xkb_keymap_min_keycode")
		purego.RegisterLibFunc(&l.maxKeycode, h, "xkb_keymap_max_keycode")
		purego.RegisterLibFunc(&l.numLevelsForKey, h, "xkb_keymap_num_levels_for_key")
		purego.RegisterLibFunc(&l.symsByLevel, h, "xkb_keymap_key_get_syms_by_level")
		purego.RegisterLibFunc(&l.modsForLevel, h, "xkb_keymap_key_get_mods_for_level")
		purego.RegisterLibFunc(&l.modGetIndex, h, "xkb_keymap_mod_get_index")
		purego.RegisterLibFunc(&l.keysymToUTF32, h, "xkb_keysym_to_utf32")
		xkb = l
	})
	return xkb, xkbErr
}

func cstr(s string) []byte { return append([]byte(s), 0) }

const xkbModInvalid = 0xFFFFFFFF

// buildKeymap replica _mapa_teclas: recorre todas las teclas y niveles de la
// distribución y arma carácter → (keycode evdev, modificadores evdev),
// prefiriendo la combinación con menos modificadores.
func buildKeymap(layout, variant string) (*keymap, error) {
	l, err := loadXKB()
	if err != nil {
		return nil, err
	}
	ctx := l.contextNew(0)
	bRules, bModel, bLayout, bVariant := cstr("evdev"), cstr("pc105"), cstr(layout), cstr(variant)
	names := &xkbRuleNames{
		rules:   uintptr(unsafe.Pointer(&bRules[0])),
		model:   uintptr(unsafe.Pointer(&bModel[0])),
		layout:  uintptr(unsafe.Pointer(&bLayout[0])),
		variant: uintptr(unsafe.Pointer(&bVariant[0])),
	}
	km := l.keymapNewFromName(ctx, names, 0)
	runtime.KeepAlive(bRules)
	runtime.KeepAlive(bModel)
	runtime.KeepAlive(bLayout)
	runtime.KeepAlive(bVariant)
	if km == 0 {
		l.contextUnref(ctx)
		return nil, fmt.Errorf("libxkbcommon no conoce la distribución %s", layout)
	}
	// Bit de cada modificador → tecla evdev que lo produce, en el orden del
	// dict de Python (Shift, Mod5, Control, Mod1).
	type modBit struct {
		bit  uint32
		code int
	}
	var modEvdev []modBit
	for _, m := range []struct {
		name string
		code int
	}{{"Shift", keyLeftShift}, {"Mod5", keyRightAlt}, {"Control", keyLeftCtrl}, {"Mod1", keyLeftAlt}} {
		idx := l.modGetIndex(km, m.name)
		if idx == xkbModInvalid {
			continue
		}
		bit := uint32(1) << idx
		replaced := false
		for i := range modEvdev {
			if modEvdev[i].bit == bit {
				modEvdev[i].code = m.code // dict: misma clave, conserva el lugar
				replaced = true
			}
		}
		if !replaced {
			modEvdev = append(modEvdev, modBit{bit, m.code})
		}
	}
	var lockBit uint32
	if lock := l.modGetIndex(km, "Lock"); lock != xkbModInvalid {
		lockBit = uint32(1) << lock
	}

	res := &keymap{chars: map[rune]*combo{}, muertas: map[uint32]combo{}}
	var masks [16]uint32
	minKC, maxKC := l.minKeycode(km), l.maxKeycode(km)
	for kc := minKC; kc <= maxKC; kc++ {
		levels := l.numLevelsForKey(km, kc, 0)
		for level := uint32(0); level < levels; level++ {
			var syms *uint32
			n := l.symsByLevel(km, kc, 0, level, &syms)
			if n != 1 || syms == nil {
				continue
			}
			sym := *syms
			nm := int(l.modsForLevel(km, kc, 0, level, &masks[0], uintptr(len(masks))))
			if nm > len(masks) {
				nm = len(masks)
			}
			var opciones [][]int
			for i := 0; i < nm; i++ {
				m := masks[i]
				if m&lockBit != 0 {
					continue
				}
				var sum uint32
				mods := []int{}
				for _, mb := range modEvdev {
					if m&mb.bit != 0 {
						sum += mb.bit
						mods = append(mods, mb.code)
					}
				}
				if sum != m {
					continue // usa modificadores sin tecla física conocida
				}
				opciones = append(opciones, mods)
			}
			if len(opciones) == 0 {
				continue
			}
			best := opciones[0]
			for _, o := range opciones[1:] {
				if len(o) < len(best) {
					best = o
				}
			}
			c := combo{int(kc) - 8, best}
			if isDeadKeysym(sym) {
				if cur, ok := res.muertas[sym]; !ok || pesoLess(c, cur) {
					res.muertas[sym] = c
				}
				continue
			}
			cp := l.keysymToUTF32(sym)
			if cp == 0 {
				continue
			}
			ch := rune(cp)
			if cur, ok := res.chars[ch]; !ok || pesoLess(c, *cur) {
				cc := c
				res.chars[ch] = &cc
			}
		}
	}
	l.keymapUnref(km)
	l.contextUnref(ctx)
	return res, nil
}
