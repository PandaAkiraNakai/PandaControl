// Package py reúne pequeñas réplicas de la semántica de Python que el backend
// original usa sin pensarlo: truthiness, int()/float() de strings, slicing por
// caracteres, str.split()/splitlines(), parse_qs(), repr(), etc. Mantenerlas
// idénticas es lo que permite que el port sea un reemplazo directo.
package py

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"apppanda/internal/pyjson"
)

// Error es una excepción "de Python" que el servidor HTTP convierte en 500
// con el mismo mensaje que daría CPython.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

// Raise lanza un *Error (panic recuperado por el servidor HTTP).
func Raise(format string, args ...any) {
	panic(&Error{Msg: fmt.Sprintf(format, args...)})
}

// Truthy replica bool(v) de Python.
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	case []string:
		return len(x) > 0
	case *pyjson.Obj:
		return x != nil && x.Len() > 0
	}
	return true
}

// TypeName devuelve el nombre de tipo de Python para un valor decodificado.
func TypeName(v any) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case string:
		return "str"
	case int, int64:
		return "int"
	case float64:
		return "float"
	case []any:
		return "list"
	case *pyjson.Obj:
		return "dict"
	}
	return fmt.Sprintf("%T", v)
}

// Str es str(v) de Python para valores decodificados de JSON.
func Str(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return pyjson.FloatRepr(x)
	}
	return Repr(v)
}

// Repr es repr(v) de Python (lo justo para mensajes de error).
func Repr(v any) string {
	switch x := v.(type) {
	case string:
		return reprStr(x)
	case nil, bool, int, int64, float64:
		return Str(v)
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = Repr(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case *pyjson.Obj:
		parts := []string{}
		for _, p := range x.Pairs() {
			parts = append(parts, reprStr(p.K)+": "+Repr(p.V))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return fmt.Sprint(v)
}

func reprStr(s string) string {
	q := byte('\'')
	if strings.Contains(s, "'") && !strings.Contains(s, "\"") {
		q = '"'
	}
	var b strings.Builder
	b.WriteByte(q)
	for _, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == rune(q):
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case !unicode.IsPrint(r) && r > 0x7f:
			if r <= 0xff {
				fmt.Fprintf(&b, `\x%02x`, r)
			} else if r <= 0xffff {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				fmt.Fprintf(&b, `\U%08x`, r)
			}
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte(q)
	return b.String()
}

// Trunc es s[:n] de Python (por caracteres, no bytes).
func Trunc(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n { // atajo: nunca hay más runas que bytes
		return s
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos]
		}
		i++
	}
	return s
}

// Len es len(s) de Python (caracteres).
func Len(s string) int { return utf8.RuneCountInString(s) }

// Mid devuelve s[len(prefix):-len(suffix)] con la semántica de slicing de
// Python (cadena vacía si los índices se cruzan, nunca un panic).
func Mid(s, prefix, suffix string) string {
	start, end := len(prefix), len(s)-len(suffix)
	if start > len(s) || end <= start {
		return ""
	}
	return s[start:end]
}

// Strip es str.strip() sin argumentos (espacios Unicode).
func Strip(s string) string { return strings.TrimFunc(s, isSpace) }

// isSpace replica str.isspace() de Python por carácter.
func isSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\r', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x1f, 0x85:
		return true
	}
	return unicode.IsSpace(r)
}

// Split es str.split() sin argumentos.
func Split(s string) []string { return strings.FieldsFunc(s, isSpace) }

// SplitN es str.split(None, maxsplit): el último elemento conserva el resto
// de la línea (sin espacios iniciales pero con los finales).
func SplitN(s string, maxsplit int) []string {
	out := []string{}
	i := 0
	for len(out) < maxsplit {
		for i < len(s) {
			r, w := utf8.DecodeRuneInString(s[i:])
			if !isSpace(r) {
				break
			}
			i += w
		}
		if i >= len(s) {
			return out
		}
		j := i
		for j < len(s) {
			r, w := utf8.DecodeRuneInString(s[j:])
			if isSpace(r) {
				break
			}
			j += w
		}
		out = append(out, s[i:j])
		i = j
	}
	for i < len(s) {
		r, w := utf8.DecodeRuneInString(s[i:])
		if !isSpace(r) {
			break
		}
		i += w
	}
	if i < len(s) {
		out = append(out, s[i:])
	}
	return out
}

// Splitlines es str.splitlines() (sin conservar los saltos).
func Splitlines(s string) []string {
	out := []string{}
	start := 0
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			out = append(out, s[start:i])
			i += w
			start = i
			continue
		case '\r':
			out = append(out, s[start:i])
			i += w
			if i < len(s) && s[i] == '\n' {
				i++
			}
			start = i
			continue
		}
		i += w
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// Partition es str.partition(sep).
func Partition(s, sep string) (string, string, string) {
	if i := strings.Index(s, sep); i >= 0 {
		return s[:i], sep, s[i+len(sep):]
	}
	return s, "", ""
}

// IsDigit replica str.isdigit() (dígitos ASCII y Unicode Nd), falso si vacío.
func IsDigit(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// ParseInt replica int(str) de Python: tolera espacios, signo y guiones bajos
// entre dígitos. ok=false equivale a ValueError.
func ParseInt(s string) (int, bool) {
	s = Strip(s)
	if s == "" {
		return 0, false
	}
	sign := ""
	if s[0] == '+' || s[0] == '-' {
		if s[0] == '-' {
			sign = "-"
		}
		s = s[1:]
	}
	if s == "" || s[0] == '_' || s[len(s)-1] == '_' || strings.Contains(s, "__") {
		return 0, false
	}
	var digits strings.Builder
	for _, r := range s {
		switch {
		case r == '_':
			continue
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case unicode.IsDigit(r):
			digits.WriteRune('0' + rune(unicodeDigitValue(r)))
		default:
			return 0, false
		}
	}
	n, err := strconv.ParseInt(sign+digits.String(), 10, 64)
	if err != nil {
		return 0, false
	}
	return int(n), true
}

func unicodeDigitValue(r rune) int {
	// Los bloques Nd de Unicode son tramos contiguos de 10 dígitos.
	for d := 0; d < 10; d++ {
		if unicode.IsDigit(r-rune(d)) && !unicode.IsDigit(r-rune(d)-1) {
			return d
		}
	}
	return 0
}

// ParseFloat replica float(str) de Python.
func ParseFloat(s string) (float64, bool) {
	s = Strip(s)
	if s == "" {
		return 0, false
	}
	low := strings.ToLower(strings.TrimLeft(s, "+-"))
	switch low {
	case "inf", "infinity":
		if strings.HasPrefix(s, "-") {
			return math.Inf(-1), true
		}
		return math.Inf(1), true
	case "nan":
		return math.NaN(), true
	}
	if strings.Contains(s, "__") || strings.HasPrefix(strings.TrimLeft(s, "+-"), "_") || strings.HasSuffix(s, "_") {
		return 0, false
	}
	clean := strings.ReplaceAll(s, "_", "")
	if strings.ContainsAny(clean, "xXpP") { // Go aceptaría hex floats; Python no
		return 0, false
	}
	f, err := strconv.ParseFloat(clean, 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

// ToInt replica int(v) para un valor decodificado de JSON. ok=false equivale
// a ValueError/TypeError.
func ToInt(v any) (int, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return int(x), true // trunca hacia cero, como int()
	case string:
		return ParseInt(x)
	}
	return 0, false
}

// ToFloat replica float(v) para un valor decodificado de JSON.
func ToFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case float64:
		return x, true
	case string:
		return ParseFloat(x)
	}
	return 0, false
}

// ParseQS replica urllib.parse.parse_qs (sin valores vacíos) quedándose con
// el primer valor de cada clave, como hace el backend con {k: v[0]}.
func ParseQS(rawQuery string) map[string]string {
	out := map[string]string{}
	for _, all := range ParseQSAll(rawQuery) {
		if _, ok := out[all[0]]; !ok {
			out[all[0]] = all[1]
		}
	}
	return out
}

// ParseQSAll devuelve los pares (nombre, valor) en orden, descartando los
// que no traen valor (keep_blank_values=False).
func ParseQSAll(rawQuery string) [][2]string {
	var out [][2]string
	for _, field := range strings.Split(rawQuery, "&") {
		if field == "" {
			continue
		}
		name, eq, value := Partition(field, "=")
		if eq == "" || value == "" {
			continue
		}
		n, v := unquotePlusLoose(name), unquotePlusLoose(value)
		out = append(out, [2]string{n, v})
	}
	return out
}

// unquotePlusLoose decodifica %XX válidos y deja intactos los inválidos,
// como unquote_plus de Python (que nunca falla).
func unquotePlusLoose(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	return UnquoteLoose(s)
}

// UnquoteLoose es urllib.parse.unquote: decodifica los %XX válidos y deja el
// resto tal cual; los bytes resultantes se leen como UTF-8 con reemplazo.
func UnquoteLoose(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			v, _ := strconv.ParseUint(s[i+1:i+3], 16, 8)
			b = append(b, byte(v))
			i += 2
			continue
		}
		b = append(b, s[i])
	}
	return strings.ToValidUTF8(string(b), "�")
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// FormatF0 es format(v, ".0f") de Python.
func FormatF0(v float64) string { return strconv.FormatFloat(v, 'f', 0, 64) }

// Lower es str.lower().
func Lower(s string) string { return strings.ToLower(s) }

// RoundHalfEven es round(x) de Python 3 (redondeo bancario) a entero.
func RoundHalfEven(x float64) int { return int(math.RoundToEven(x)) }

// UniversalNewlines replica el modo texto de subprocess (text=True): \r\n y
// \r se convierten en \n.
func UniversalNewlines(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}
