package pyjson

import (
	"math"
	"testing"
)

// Valores esperados generados con repr() de CPython 3.14.
func TestFloatReprComoPython(t *testing.T) {
	cases := []struct {
		v    float64
		want string
	}{
		{0.0, "0.0"}, {math.Copysign(0, -1), "-0.0"}, {1.0, "1.0"}, {12.0, "12.0"}, {0.1, "0.1"},
		{1e-05, "1e-05"}, {0.0001, "0.0001"}, {1e16, "1e+16"}, {1e15, "1000000000000000.0"},
		{123456789012345678.0, "1.2345678901234568e+17"}, {1.5e-07, "1.5e-07"}, {93.0, "93.0"},
		{33.42745374717623, "33.42745374717623"}, {2.5, "2.5"}, {1.0 / 3, "0.3333333333333333"},
		{-7.25, "-7.25"}, {1e22, "1e+22"}, {5e-324, "5e-324"},
		{1.7976931348623157e308, "1.7976931348623157e+308"}, {100.0, "100.0"}, {0.000123, "0.000123"},
	}
	for _, c := range cases {
		if got := FloatRepr(c.v); got != c.want {
			t.Errorf("FloatRepr(%v) = %q, quiero %q", c.v, got, c.want)
		}
	}
}

func TestMarshalComoJSONDumps(t *testing.T) {
	o := New("a", "ñ\"\\\n\t\x01\x7f <>&", "b", []any{int64(1), 2.0, nil, true})
	want := "{\"a\": \"ñ\\\"\\\\\\n\\t\\u0001\x7f <>&\", \"b\": [1, 2.0, null, true]}"
	if got := MarshalString(o); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestObjConservaOrdenYActualizaEnSuSitio(t *testing.T) {
	o := New("type", "x", "ts", 1)
	o.Update(New("type", "y", "z", 2))
	if got := MarshalString(o); got != `{"type": "y", "ts": 1, "z": 2}` {
		t.Fatal(got)
	}
}

func TestDecodeDistingueEnterosYReales(t *testing.T) {
	v, err := Decode([]byte(`{"b": 1, "a": 1.0, "c": [true, null, "x"], "b": 3}`))
	if err != nil {
		t.Fatal(err)
	}
	o := v.(*Obj)
	if got := MarshalString(o); got != `{"b": 3, "a": 1.0, "c": [true, null, "x"]}` {
		t.Fatal(got)
	}
	if _, ok := o.GetOr("b", nil).(int64); !ok {
		t.Fatal("b debería ser int64")
	}
	if _, err := Decode([]byte(`{"a": 1} x`)); err == nil {
		t.Fatal("datos extra deberían fallar")
	}
}
