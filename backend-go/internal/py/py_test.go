package py

import (
	"reflect"
	"testing"
)

func TestSplitN(t *testing.T) {
	got := SplitN("  123 root   1.0  0.5 kworker/0:1 extra  ", 4)
	want := []string{"123", "root", "1.0", "0.5", "kworker/0:1 extra  "}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
	if got := SplitN("a b", 4); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("%q", got)
	}
}

func TestSplitlines(t *testing.T) {
	got := Splitlines("a\nb\r\nc\rd e\u0085f\n")
	want := []string{"a", "b", "c", "d", "e", "f"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
	if got := Splitlines(""); len(got) != 0 {
		t.Fatal("vacío")
	}
}

func TestParseQSDescartaVacios(t *testing.T) {
	q := ParseQS("dir=&rel=a%2Fb&name=x+y&name=z&solo&n=%ZZ")
	if _, ok := q["dir"]; ok {
		t.Fatal("dir vacío no debería estar")
	}
	if q["rel"] != "a/b" || q["name"] != "x y" || q["n"] != "%ZZ" {
		t.Fatalf("%v", q)
	}
}

func TestParseIntComoPython(t *testing.T) {
	for in, want := range map[string]int{" 10 ": 10, "+5": 5, "-3": -3, "1_000": 1000} {
		if n, ok := ParseInt(in); !ok || n != want {
			t.Errorf("ParseInt(%q) = %d,%v", in, n, ok)
		}
	}
	for _, in := range []string{"", "abc", "1.0", "_1", "1__0", "0x10"} {
		if _, ok := ParseInt(in); ok {
			t.Errorf("ParseInt(%q) debería fallar", in)
		}
	}
}

func TestTruncYMid(t *testing.T) {
	if Trunc("ñandú", 3) != "ñan" {
		t.Fatal(Trunc("ñandú", 3))
	}
	if Mid("/api/v1/apps/icon", "/api/v1/apps/", "/icon") != "" {
		t.Fatal("Mid cruzado debería dar vacío")
	}
	if Mid("/api/v1/apps/x/icon", "/api/v1/apps/", "/icon") != "x" {
		t.Fatal("Mid")
	}
}

func TestRepr(t *testing.T) {
	if Repr("ab") != "'ab'" || Repr("a'b") != `"a'b"` || Repr(nil) != "None" {
		t.Fatal(Repr("ab"), Repr("a'b"))
	}
}
