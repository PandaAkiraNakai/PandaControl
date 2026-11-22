package core

import (
	"os"
	"path/filepath"
	"testing"
)

// Esperados generados con mimetypes.guess_type de CPython 3.14 en esta máquina.
func TestGuessTypeComoPython(t *testing.T) {
	cases := map[string]string{
		"a.png": "image/png", "A.PNG": "image/png", "x.tar.gz": "application/x-tar",
		"x.tgz": "application/x-tar", "x.svgz": "image/svg+xml", "x.txt": "text/plain",
		"x.TXT": "text/plain", "x.json": "application/json", "x.webp": "image/webp",
		"x": "", "x.gz": "", "x.Z": "", ".bashrc": "", "x.unknownext": "",
		"x.md": "text/markdown", "x.jpg": "image/jpeg",
	}
	for name, want := range cases {
		if got := GuessType(name); got != want {
			t.Errorf("GuessType(%q) = %q, quiero %q", name, got, want)
		}
	}
}

func TestRealpath(t *testing.T) {
	dir := t.TempDir()
	base, _ := filepath.EvalSymlinks(dir)
	if err := os.Mkdir(filepath.Join(base, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(base, "afuera")); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		base + "/sub/../sub/./":                      base + "/sub",
		base + "/no/existe/..":                       base + "/no",
		base + "/afuera/passwd":                      "/etc/passwd",
		base + "/../" + filepath.Base(base) + "/sub": base + "/sub",
	}
	for in, want := range cases {
		got, err := Realpath(in, false)
		if err != nil || got != want {
			t.Errorf("Realpath(%q) = %q, %v; quiero %q", in, got, err, want)
		}
	}
	if _, err := Realpath(base+"/no/existe", true); err == nil {
		t.Error("strict con ruta inexistente debería fallar")
	}
	if !RelativeTo(base+"/sub", base) || RelativeTo(base+"x", base) || RelativeTo("/etc/passwd", base) {
		t.Error("RelativeTo")
	}
}

func TestRunMarcadores(t *testing.T) {
	if got := Run([]string{"no-existe-este-binario-xyz"}, 5e9, nil); got != "<no encontrado: no-existe-este-binario-xyz>" {
		t.Fatal(got)
	}
	if got := Run([]string{"sh", "-c", "exit 3"}, 5e9, nil); got != "<exit 3>" {
		t.Fatal(got)
	}
	if got := Run([]string{"sh", "-c", "printf 'a\\r\\nb'; echo err >&2"}, 5e9, nil); got != "a\nberr\n" {
		t.Fatalf("%q", got)
	}
	if got := Run([]string{"sleep", "5"}, 2e8, nil); got != "<timeout>" {
		t.Fatal(got)
	}
}

func TestPurePathYExpandUser(t *testing.T) {
	if PurePath("/a//b/./c/") != "/a/b/c" || PurePath("a/../b") != "a/../b" {
		t.Fatal(PurePath("/a//b/./c/"))
	}
	t.Setenv("HOME", "/home/prueba")
	if ExpandUser("~/x") != "/home/prueba/x" || ExpandUser("x/~") != "x/~" {
		t.Fatal(ExpandUser("~/x"))
	}
}
