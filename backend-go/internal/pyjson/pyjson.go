// Package pyjson serializa y deserializa JSON igual que el backend Python
// (json.dumps(..., ensure_ascii=False, default=str) y json.loads).
//
// La salida es byte a byte la misma que la de Python: separadores ", " y
// ": ", claves en orden de inserción (Obj), caracteres no ASCII sin escapar y
// floats con el formato de repr() (12.0, 1e-05, 1e+16). Así los clientes que
// esperan un Int nunca reciben "12.0" ni al revés.
package pyjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// KV es un par clave/valor de un Obj.
type KV struct {
	K string
	V any
}

// Obj es un objeto JSON que conserva el orden de inserción, como un dict de
// Python. Asignar una clave que ya existe actualiza el valor en su sitio.
type Obj struct {
	kv []KV
}

// New arma un Obj a partir de pares clave, valor: New("a", 1, "b", 2).
func New(pairs ...any) *Obj {
	o := &Obj{kv: make([]KV, 0, len(pairs)/2)}
	for i := 0; i+1 < len(pairs); i += 2 {
		k, _ := pairs[i].(string)
		o.Set(k, pairs[i+1])
	}
	return o
}

// Set asigna k=v (como d[k] = v en Python).
func (o *Obj) Set(k string, v any) *Obj {
	for i := range o.kv {
		if o.kv[i].K == k {
			o.kv[i].V = v
			return o
		}
	}
	o.kv = append(o.kv, KV{k, v})
	return o
}

// Get devuelve el valor de k y si existe.
func (o *Obj) Get(k string) (any, bool) {
	if o == nil {
		return nil, false
	}
	for _, p := range o.kv {
		if p.K == k {
			return p.V, true
		}
	}
	return nil, false
}

// GetOr es dict.get(k, def).
func (o *Obj) GetOr(k string, def any) any {
	if v, ok := o.Get(k); ok {
		return v
	}
	return def
}

// Has indica si la clave existe.
func (o *Obj) Has(k string) bool {
	_, ok := o.Get(k)
	return ok
}

// Delete quita la clave si existe.
func (o *Obj) Delete(k string) {
	for i := range o.kv {
		if o.kv[i].K == k {
			o.kv = append(o.kv[:i], o.kv[i+1:]...)
			return
		}
	}
}

// Keys devuelve las claves en orden.
func (o *Obj) Keys() []string {
	if o == nil {
		return nil
	}
	out := make([]string, len(o.kv))
	for i, p := range o.kv {
		out[i] = p.K
	}
	return out
}

// Pairs devuelve los pares en orden (no copiar para mutar).
func (o *Obj) Pairs() []KV {
	if o == nil {
		return nil
	}
	return o.kv
}

// Len es la cantidad de claves.
func (o *Obj) Len() int {
	if o == nil {
		return 0
	}
	return len(o.kv)
}

// Update copia las claves de other (como {**a, **b} o dict.update).
func (o *Obj) Update(other *Obj) *Obj {
	if other == nil {
		return o
	}
	for _, p := range other.kv {
		o.Set(p.K, p.V)
	}
	return o
}

// Copy hace una copia superficial.
func (o *Obj) Copy() *Obj {
	if o == nil {
		return nil
	}
	c := &Obj{kv: make([]KV, len(o.kv))}
	copy(c.kv, o.kv)
	return c
}

// MarshalJSON permite usar Obj con encoding/json si hiciera falta.
func (o *Obj) MarshalJSON() ([]byte, error) { return Marshal(o), nil }

// Ordered es cualquier mapa con orden propio (por ejemplo, la config TOML).
type Ordered interface {
	OrderedPairs() []KV
}

// Raw es JSON ya serializado que se inserta tal cual.
type Raw []byte

// ─── Encoder ─────────────────────────────────────────────────────────────────

// Marshal serializa v como lo haría json.dumps(v, ensure_ascii=False, default=str).
func Marshal(v any) []byte {
	var b bytes.Buffer
	encode(&b, v)
	return b.Bytes()
}

// MarshalString es Marshal devolviendo string.
func MarshalString(v any) string { return string(Marshal(v)) }

func encode(b *bytes.Buffer, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		writeString(b, x)
	case int:
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case int8:
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case int16:
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case int32:
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case uint:
		b.WriteString(strconv.FormatUint(uint64(x), 10))
	case uint8:
		b.WriteString(strconv.FormatUint(uint64(x), 10))
	case uint16:
		b.WriteString(strconv.FormatUint(uint64(x), 10))
	case uint32:
		b.WriteString(strconv.FormatUint(uint64(x), 10))
	case uint64:
		b.WriteString(strconv.FormatUint(x, 10))
	case float64:
		b.WriteString(FloatRepr(x))
	case float32:
		b.WriteString(FloatRepr(float64(x)))
	case json.Number:
		b.WriteString(string(x))
	case Raw:
		b.Write(x)
	case *Obj:
		if x == nil {
			b.WriteString("null")
			return
		}
		writePairs(b, x.kv)
	case Ordered:
		writePairs(b, x.OrderedPairs())
	case []any:
		writeList(b, len(x), func(i int) any { return x[i] })
	case []string:
		writeList(b, len(x), func(i int) any { return x[i] })
	case []*Obj:
		writeList(b, len(x), func(i int) any { return x[i] })
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		pairs := make([]KV, len(keys))
		for i, k := range keys {
			pairs[i] = KV{k, x[k]}
		}
		writePairs(b, pairs)
	case error:
		writeString(b, x.Error())
	case fmt.Stringer:
		writeString(b, x.String())
	default:
		rv := reflect.ValueOf(v)
		switch rv.Kind() {
		case reflect.Slice, reflect.Array:
			if rv.Kind() == reflect.Slice && rv.IsNil() {
				b.WriteString("[]")
				return
			}
			writeList(b, rv.Len(), func(i int) any { return rv.Index(i).Interface() })
		case reflect.Pointer:
			if rv.IsNil() {
				b.WriteString("null")
				return
			}
			encode(b, rv.Elem().Interface())
		default:
			// default=str de Python: cualquier otra cosa se vuelve su texto.
			writeString(b, fmt.Sprint(v))
		}
	}
}

func writePairs(b *bytes.Buffer, pairs []KV) {
	b.WriteByte('{')
	for i, p := range pairs {
		if i > 0 {
			b.WriteString(", ")
		}
		writeString(b, p.K)
		b.WriteString(": ")
		encode(b, p.V)
	}
	b.WriteByte('}')
}

func writeList(b *bytes.Buffer, n int, at func(int) any) {
	b.WriteByte('[')
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteString(", ")
		}
		encode(b, at(i))
	}
	b.WriteByte(']')
}

const hexDigits = "0123456789abcdef"

// writeString escapa como json.dumps con ensure_ascii=False: solo comillas,
// barra invertida y caracteres de control < 0x20.
func writeString(b *bytes.Buffer, s string) {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			if c < 0x20 {
				b.WriteString(`\u00`)
				b.WriteByte(hexDigits[c>>4])
				b.WriteByte(hexDigits[c&0xF])
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte('"')
}

// FloatRepr formatea un float64 como repr() de Python.
func FloatRepr(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	if f == 0 {
		if math.Signbit(f) {
			return "-0.0"
		}
		return "0.0"
	}
	// Dígitos mínimos que reproducen el valor (igual que repr): "d.ddde±XX".
	e := strconv.FormatFloat(f, 'e', -1, 64)
	neg := false
	if e[0] == '-' {
		neg = true
		e = e[1:]
	}
	ePos := strings.IndexByte(e, 'e')
	mant, expStr := e[:ePos], e[ePos+1:]
	exp, _ := strconv.Atoi(expStr)
	digits := strings.Replace(mant, ".", "", 1)
	decpt := exp + 1 // posición del punto decimal respecto de los dígitos
	var out string
	if decpt <= -4 || decpt > 16 {
		// Notación exponencial: d[.ddd]e±XX (al menos dos dígitos de exponente).
		m := digits[:1]
		if len(digits) > 1 {
			m += "." + digits[1:]
		}
		sign := "+"
		ex := decpt - 1
		if ex < 0 {
			sign = "-"
			ex = -ex
		}
		es := strconv.Itoa(ex)
		if len(es) < 2 {
			es = "0" + es
		}
		out = m + "e" + sign + es
	} else if decpt <= 0 {
		out = "0." + strings.Repeat("0", -decpt) + digits
	} else if decpt >= len(digits) {
		out = digits + strings.Repeat("0", decpt-len(digits)) + ".0"
	} else {
		out = digits[:decpt] + "." + digits[decpt:]
	}
	if neg {
		return "-" + out
	}
	return out
}

// ─── Decoder ─────────────────────────────────────────────────────────────────

// Decode parsea JSON como json.loads: objetos → *Obj (con orden), arrays →
// []any, enteros → int64, reales → float64.
func Decode(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("Extra data")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	return decodeFrom(dec, tok)
}

func decodeFrom(dec *json.Decoder, tok json.Token) (any, error) {
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			o := &Obj{}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, ok := kt.(string)
				if !ok {
					return nil, errors.New("clave no string")
				}
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				o.Set(k, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return o, nil
		case '[':
			list := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return list, nil
		}
		return nil, errors.New("delimitador inesperado")
	case json.Number:
		s := string(t)
		if !strings.ContainsAny(s, ".eE") {
			if n, err := strconv.ParseInt(s, 10, 64); err == nil {
				return n, nil
			}
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, err
		}
		return f, nil
	default:
		return t, nil // string, bool, nil
	}
}
