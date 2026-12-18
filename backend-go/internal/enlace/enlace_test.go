package enlace

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"apppanda/internal/config"
	"apppanda/internal/pyjson"
)

type pubFalso struct {
	mu     sync.Mutex
	subs   int
	evs    []string
	ultimo *pyjson.Obj
}

func (p *pubFalso) Publish(t string, o *pyjson.Obj) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.evs = append(p.evs, t)
	p.ultimo = o
}

func (p *pubFalso) SubscriberCount() int { return p.subs }

func nuevo(t *testing.T, pub *pubFalso, extra string) *Enlace {
	t.Helper()
	dir := t.TempDir()
	cfg, err := config.Parse("[enlace]\ncache_dir = \"" + dir + "/cache\"\ndescargas = \"" + dir +
		"/desc\"\nsocket = \"" + dir + "/e.sock\"\n" + extra)
	if err != nil {
		t.Fatal(err)
	}
	config.ApplyDefaults(cfg)
	return New(cfg, pub, nil)
}

func TestAvisosColaAckYReplay(t *testing.T) {
	pub := &pubFalso{}
	e := nuevo(t, pub, "")
	a, entregado := e.Avisar("", "hola")
	if entregado {
		t.Fatal("sin suscriptores no debería contar como entregado")
	}
	if a.Titulo != e.Hostname() {
		t.Fatalf("título por defecto = %q", a.Titulo)
	}
	b, _ := e.Avisar("t", "chao")
	rp := e.Replay()
	if len(rp) != 2 || rp[0].Tipo != "aviso" {
		t.Fatalf("replay = %+v", rp)
	}
	if !e.AckAviso(a.ID) || e.AckAviso(a.ID) {
		t.Fatal("ack debería quitar una sola vez")
	}
	rp = e.Replay()
	if len(rp) != 1 || rp[0].Data.GetOr("id", "") != b.ID {
		t.Fatalf("tras el ack queda %+v", rp)
	}
	// Vencimiento.
	e.vencer(time.Now().Add(avisoTTL + time.Minute))
	if len(e.Replay()) != 0 {
		t.Fatal("los avisos vencidos no deberían reenviarse")
	}
}

func TestAvisosTope(t *testing.T) {
	e := nuevo(t, &pubFalso{}, "")
	for i := 0; i < avisosMax+10; i++ {
		e.Avisar("x", "y")
	}
	if n := len(e.Replay()); n != avisosMax {
		t.Fatalf("cola = %d, se esperaba %d", n, avisosMax)
	}
}

func TestNombreSeguro(t *testing.T) {
	casos := map[string]string{
		"foto.jpg":          "foto.jpg",
		"../../etc/passwd":  "passwd",
		"a\\b\\c.txt":       "c.txt",
		"..":                "",
		"":                  "",
		"con\x00nulo\n.txt": "connulo.txt",
	}
	for in, want := range casos {
		if got := nombreSeguro(in); got != want {
			t.Errorf("nombreSeguro(%q) = %q, quiero %q", in, got, want)
		}
	}
	largo := strings.Repeat("á", 300) + ".pdf"
	if got := nombreSeguro(largo); !strings.HasSuffix(got, ".pdf") || len([]rune(got)) > 200 {
		t.Errorf("nombre largo mal recortado: %d runas", len([]rune(got)))
	}
}

func TestRecibirNoPisa(t *testing.T) {
	e := nuevo(t, &pubFalso{}, "")
	p1, err := e.Recibir("nota.txt", strings.NewReader("uno"), 3)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := e.Recibir("nota.txt", strings.NewReader("dos"), 3)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(p1) != "nota.txt" || filepath.Base(p2) != "nota (2).txt" {
		t.Fatalf("rutas %s %s", p1, p2)
	}
	if b, _ := os.ReadFile(p1); string(b) != "uno" {
		t.Fatal("se pisó el primero")
	}
	if _, err := e.Recibir("corto.txt", strings.NewReader("ab"), 5); err == nil {
		t.Fatal("una subida incompleta debería fallar")
	}
	ents, _ := os.ReadDir(e.Descargas())
	for _, en := range ents {
		if strings.HasSuffix(en.Name(), ".part") {
			t.Fatalf("quedó un temporal: %s", en.Name())
		}
	}
}

func TestCerca(t *testing.T) {
	pub := &pubFalso{}
	e := nuevo(t, pub, "")
	_, lan, _ := net.ParseCIDR("192.168.1.21/24")
	redes := []*net.IPNet{lan}
	e.ActualizarCelu("Honor", 80, false, []string{"192.168.1.5", "basura"})
	if ok, _ := e.cerca(redes); ok {
		t.Fatal("sin SSE conectado no puede contar como cerca")
	}
	pub.subs = 1
	if ok, m := e.cerca(redes); !ok {
		t.Fatalf("debería estar cerca: %s", m)
	}
	e.ActualizarCelu("", 80, false, []string{"10.0.0.7"})
	if ok, _ := e.cerca(redes); ok {
		t.Fatal("otra red no es cerca")
	}
	e.ActualizarCelu("", 80, false, []string{})
	if ok, m := e.cerca(redes); ok || !strings.Contains(m, "datos") {
		t.Fatalf("sin IPs privadas: %v %s", ok, m)
	}
}

func TestPortapapelesNoRebota(t *testing.T) {
	e := nuevo(t, &pubFalso{}, "")
	e.mu.Lock()
	e.clipRemoto = "del celu"
	e.mu.Unlock()
	if e.cambioPortapapeles("del celu") {
		t.Fatal("lo que llegó del celu no debe volver")
	}
	if !e.cambioPortapapeles("nuevo") {
		t.Fatal("un texto nuevo sí viaja")
	}
	e.MandarPortapapeles("nuevo")
	if e.cambioPortapapeles("nuevo") {
		t.Fatal("no se reenvía lo mismo dos veces")
	}
}

func pedirSocket(t *testing.T, path string, p Peticion, fds []int) Respuesta {
	t.Helper()
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	b, _ := json.Marshal(p)
	var oob []byte
	if len(fds) > 0 {
		oob = syscall.UnixRights(fds...)
	}
	if _, _, err := c.WriteMsgUnix(append(b, '\n'), oob, nil); err != nil {
		t.Fatal(err)
	}
	var r Respuesta
	if err := json.NewDecoder(c).Decode(&r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSocketAvisarYEnviar(t *testing.T) {
	pub := &pubFalso{subs: 1}
	e := nuevo(t, pub, "")
	if err := e.startSocket(); err != nil {
		t.Fatal(err)
	}
	sock := e.SocketPath()
	r := pedirSocket(t, sock, Peticion{Cmd: "avisar", Titulo: "T", Texto: "hola"}, nil)
	if !r.OK || r.Entregado == nil || !*r.Entregado || len(r.IDs) != 1 {
		t.Fatalf("avisar: %+v", r)
	}
	if r := pedirSocket(t, sock, Peticion{Cmd: "avisar"}, nil); r.OK {
		t.Fatal("avisar sin texto debería fallar")
	}
	// enviar: el archivo viaja como descriptor.
	f := filepath.Join(t.TempDir(), "doc.pdf")
	if err := os.WriteFile(f, []byte("contenido"), 0o600); err != nil {
		t.Fatal(err)
	}
	fh, _ := os.Open(f)
	defer fh.Close()
	r = pedirSocket(t, sock, Peticion{Cmd: "enviar", Nombres: []string{"doc.pdf"}}, []int{int(fh.Fd())})
	if !r.OK || len(r.IDs) != 1 {
		t.Fatalf("enviar: %+v", r)
	}
	s := e.Saliente(r.IDs[0])
	if s == nil || s.Nombre != "doc.pdf" || s.Tamano != 9 || s.Mime != "application/pdf" {
		t.Fatalf("saliente: %+v", s)
	}
	buf := make([]byte, 9)
	if _, err := s.F.ReadAt(buf, 0); err != nil || string(buf) != "contenido" {
		t.Fatalf("lectura del fd: %v %q", err, buf)
	}
	if r := pedirSocket(t, sock, Peticion{Cmd: "enviar", Nombres: []string{"x"}}, nil); r.OK {
		t.Fatal("enviar sin fds debería fallar")
	}
	r = pedirSocket(t, sock, Peticion{Cmd: "celu"}, nil)
	if !r.OK || r.Celu["conectado"] != true {
		t.Fatalf("celu: %+v", r)
	}
}

func TestArteNoSigueSymlinksYExigeImagen(t *testing.T) {
	e := nuevo(t, &pubFalso{}, "")
	dir := t.TempDir()
	png := filepath.Join(dir, "a.png")
	_ = os.WriteFile(png, append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 16)...), 0o600)
	secreto := filepath.Join(dir, "secreto")
	_ = os.WriteFile(secreto, []byte("contenido privado de prueba"), 0o600)
	enlaceFalso := filepath.Join(dir, "b.png")
	_ = os.Symlink(secreto, enlaceFalso)
	falso := filepath.Join(dir, "c.png")
	_ = os.WriteFile(falso, []byte("no soy una imagen, solo texto"), 0o600)
	for player, ruta := range map[string]string{"ok": png, "link": enlaceFalso, "texto": falso} {
		e.media[player] = pyjson.New("art_url", "file://"+ruta)
	}
	if e.ArteLocal("ok") != png {
		t.Fatal("un PNG real debe servirse")
	}
	if e.ArteLocal("link") != "" {
		t.Fatal("un symlink no debe servirse")
	}
	if e.ArteLocal("texto") != "" {
		t.Fatal("un .png que no es imagen no debe servirse")
	}
}

func TestNombreSinMarcasDeDireccion(t *testing.T) {
	if got := nombreSeguro("foto\u202Egpj.exe"); got != "fotogpj.exe" {
		t.Fatalf("RLO no se quitó: %q", got)
	}
}

func TestLimitadorYMarkup(t *testing.T) {
	var l limitador
	for i := 0; i < 3; i++ {
		if !l.permite("x", 3, time.Minute) {
			t.Fatal("dentro del tope debe permitir")
		}
	}
	if l.permite("x", 3, time.Minute) {
		t.Fatal("pasado el tope debe negar")
	}
	if got := escaparMarkup(`<a href="x">hola</a> & más`); got != `&lt;a href="x"&gt;hola&lt;/a&gt; &amp; más` {
		t.Fatalf("escape: %q", got)
	}
}

func TestPortapapelesVacioNoSeEscribe(t *testing.T) {
	e := nuevo(t, &pubFalso{}, "")
	if r := e.EscribirPortapapeles(" \n\t"); r != "texto vacío" {
		t.Fatalf("solo espacios = %q", r)
	}
}

func TestEstadoSinBateriaNoPisa(t *testing.T) {
	e := nuevo(t, &pubFalso{}, "")
	e.ActualizarCelu("Honor", 77, true, []string{"192.168.1.5"})
	e.ActualizarCelu("Honor", -1, false, []string{"192.168.1.5"})
	o := e.EstadoObj()
	if b, _ := o.Get("bateria"); b != 77 {
		t.Fatalf("batería = %v, quiero 77", b)
	}
	if c, _ := o.Get("cargando"); c != true {
		t.Fatalf("cargando = %v", c)
	}
}

func TestBalizaBLE(t *testing.T) {
	clave := make([]byte, 32)
	for i := range clave {
		clave[i] = byte(i)
	}
	ahora := time.Unix(1797550000, 0)
	min := ahora.Unix() / 60
	if !codigoValido(clave, CodigoBLE(clave, min), ahora) || !codigoValido(clave, CodigoBLE(clave, min-2), ahora) {
		t.Fatal("el código del minuto actual o reciente debe valer")
	}
	if codigoValido(clave, CodigoBLE(clave, min-5), ahora) {
		t.Fatal("un código viejo (repetición) no debe valer")
	}
	otra := append([]byte(nil), clave...)
	otra[0] ^= 1
	if codigoValido(clave, CodigoBLE(otra, min), ahora) {
		t.Fatal("con otra clave no debe valer")
	}

	pub := &pubFalso{}
	e := nuevo(t, pub, "ble_clave = \"000102030405060708090a0b0c0d0e0f\"\n")
	if ok, _ := e.cerca(nil); ok {
		t.Fatal("sin nada, lejos")
	}
	e.anotarBLE(-70)
	if ok, m := e.Cerca(); !ok || !strings.Contains(m, "Bluetooth") {
		t.Fatalf("con baliza reciente debe estar cerca: %v %s", ok, m)
	}
	e.ble.visto = time.Now().Add(-2 * time.Minute)
	if ok, _ := e.Cerca(); ok {
		t.Fatal("una baliza vieja no cuenta")
	}
	e.anotarBLE(-99)
	if ok, _, _ := e.BleCerca(); ok {
		t.Fatal("señal bajo el mínimo (-90) no cuenta")
	}
}
