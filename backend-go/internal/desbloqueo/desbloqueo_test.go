package desbloqueo

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"net"
	"strings"
	"testing"
	"time"
)

// Esperado generado con login_message() de apppanda-desbloqueo.py.
func TestLoginMessageComoPython(t *testing.T) {
	want := "000000010000000e007500730075006100720069006f000000180063006f006e00740072006100730065" +
		"00f10061d834dd1e00000001000000100068007900700072006c0061006e0064"
	if got := hex.EncodeToString(LoginMessage("usuario", "contraseña𝄞", 1, "hyprland")); got != want {
		t.Fatalf("got %s", got)
	}
}

func TestReadReply(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	go func() {
		var msg []byte
		msg = binary.BigEndian.AppendUint32(msg, InformationMessage)
		msg = append(msg, QString("Bienvenido")...)
		msg = binary.BigEndian.AppendUint32(msg, LoginFailed)
		_, _ = b.Write(msg[:7]) // en dos partes, como puede llegar por el socket
		time.Sleep(20 * time.Millisecond)
		_, _ = b.Write(msg[7:])
	}()
	var out bytes.Buffer
	if got := ReadReply(a, 2*time.Second, &out); got != LoginFailed {
		t.Fatalf("respuesta %d", got)
	}
	if !strings.Contains(out.String(), "plasmalogin: Bienvenido") {
		t.Fatal(out.String())
	}
	c, d := net.Pipe()
	defer c.Close()
	defer d.Close()
	if got := ReadReply(c, 100*time.Millisecond, &out); got != -1 {
		t.Fatal("sin respuesta debería dar -1")
	}
}
