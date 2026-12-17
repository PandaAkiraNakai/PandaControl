# apppanda-backend (Go)

Port a Go del backend Python de `../backend`. Es un **reemplazo directo**: lee
el mismo `/etc/apppanda-backend/config.toml`, escucha en el mismo host y
puerto, expone las mismas rutas con los mismos códigos de estado y devuelve
el mismo JSON, byte a byte (mismo orden de claves, mismos separadores, floats
con el formato de `repr()` de Python). El SSE de `/api/v1/events` mantiene el
formato de eventos y sale con HTTP/1.1, `Transfer-Encoding: chunked` y
`TCP_NODELAY`, que es lo que necesita el cliente Ktor/OkHttp de la app.

Se compilan tres binarios, con los mismos nombres que los scripts Python:

| Binario | Reemplaza a | Qué hace |
|---|---|---|
| `apppanda-backend` | `apppanda-backend.py` + `http_server.py` + `panda_*.py` + `input_control.py` + `sudo_broker.py` | Servidor HTTP/SSE, monitor y acciones |
| `sudo-app-askpass` | `sudo-app-askpass.py` | `SUDO_ASKPASS` que pide aprobación a la app |
| `apppanda-desbloqueo` | `apppanda-desbloqueo.py` | Login desde la pantalla de Plasma Login |

El protocolo entre `sudo-app-askpass` y el broker del backend
(`POST /api/v1/sudo/request` + `GET /api/v1/sudo/{rid}/wait` con
`X-Internal-Token`) es idéntico, así que cada pieza se puede cambiar por
separado (askpass Go con backend Python y al revés).

Siguen soportados niri, KDE Plasma, COSMIC y Hyprland (se detecta el
compositor en cada llamada, igual que en Python).

## Compilar

Requiere Go 1.27. Sin cgo:

```bash
cd backend-go
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o dist/ ./cmd/...
```

`sudo-app-askpass` y `apppanda-desbloqueo` quedan estáticos. `apppanda-backend`
queda enlazado de forma dinámica solo contra `ld-linux`/libc, porque abre
`libxkbcommon` con [purego](https://github.com/ebitengine/purego) para el
respaldo de teclado en KDE Plasma (donde `wtype` no funciona). Si no te hace
falta ese respaldo, la etiqueta `noxkb` da un binario 100 % estático:

```bash
CGO_ENABLED=0 go build -tags noxkb -trimpath -ldflags="-s -w" -o dist/ ./cmd/...
```

SQLite va con `modernc.org/sqlite` (Go puro) y el TOML con
`github.com/BurntSushi/toml`.

## Pruebas

```bash
go vet ./...
go test ./...            # también: go test -race ./... y go test -tags noxkb ./...
```

Los tests no tocan el escritorio ni la red: caffeine con dobles (port de
`test_caffeine.py`), servidor HTTP real en un puerto efímero con una API
falsa (port de `test_http.py`, más SSE, archivos, temas, 413/422/428), la
tabla de funciones completa (equivalente de `test_modulos.py`), el protocolo
askpass↔broker, el mensaje QDataStream del desbloqueo y las réplicas de
semántica de Python (`repr()` de floats, `str.splitlines()`, `parse_qs`,
`os.path.realpath`, `mimetypes`), con esperados generados con CPython.

Para probar el binario sin tocar el servicio instalado, usa una copia de la
config con otro puerto y otras rutas de estado:

```bash
APPPANDA_CONFIG=/ruta/a/copia.toml ./dist/apppanda-backend
```

`APPPANDA_CONFIG` también lo respetan `sudo-app-askpass` y
`apppanda-desbloqueo` (en Python tenían la ruta fija).

## Instalar

```bash
sudo bash INSTALL-go.sh              # respalda los ejecutables actuales e instala
sudo systemctl restart apppanda-backend
sudo bash INSTALL-go.sh --revertir   # rollback al último respaldo
```

Usa la misma unidad systemd, la misma regla polkit y los mismos directorios
que `../backend/INSTALL.sh`. Los respaldos quedan en
`/usr/local/lib/apppanda-backend/respaldo-<fecha>/`.

## Enlace y la CLI `panda`

El Enlace (`internal/enlace`, rutas `/api/v1/enlace/*`) reemplaza a KDE
Connect. Las herramientas del PC hablan con el daemon por un socket unix
(`/run/apppanda/enlace.sock` en el servicio del sistema;
`$XDG_RUNTIME_DIR/apppanda/enlace.sock` en el de usuario), que solo acepta al
usuario del servicio y a root:

```bash
panda avisar -t "Respaldo" "terminó bien"   # aviso al celu (o el texto por stdin)
panda celu [--json]                         # batería, red, cerca/lejos
panda sonar                                 # hace sonar el celu
panda enviar foto.jpg informe.pdf           # el celu los baja a Descargas/PandaControl
panda portapapeles "texto"                  # al portapapeles del celu
```

`panda enviar` pasa los archivos como descriptores (SCM_RIGHTS), así el
daemon no necesita permisos sobre la ruta ni ver el `/tmp` del usuario.

Agente liviano (solo Enlace y música, sin root, como servicio de usuario):

```bash
bash INSTALL-enlace-usuario.sh          # usa dist/; crea ~/.config/apppanda-enlace/config.toml
sudo ufw allow in on tailscale0 to any port 8890 proto tcp
loginctl enable-linger "$USER"          # para que `panda avisar` funcione sin sesión iniciada
```

## Estructura

```
cmd/apppanda-backend      main del daemon
cmd/sudo-app-askpass      main del askpass
cmd/apppanda-desbloqueo   main del desbloqueo
cmd/panda                 CLI del Enlace (avisar, celu, sonar, enviar, portapapeles)
internal/enlace           Enlace con el celu: avisos, notificaciones, portapapeles, archivos, música
internal/daemon           monitor, tick rápido, evento boot, cableado (apppanda-backend.py)
internal/httpserver       REST + SSE, auth Tailscale/Bearer (http_server.py)
internal/metrics          métricas, alertas, histórico y calendario (panda_metrics.py)
internal/media            pactl, playerctl, wl-clipboard (panda_media.py)
internal/screens          niri/KDE/COSMIC/Hyprland, escenas, WoL, Steam (panda_screens.py)
internal/system           red, VPS, Docker, terminal, poder, íconos (panda_system.py)
internal/power            inhibir y caffeine (panda_power.py)
internal/input            ydotoold, wtype y xkbcommon (input_control.py)
internal/sudobroker       cola de pedidos de sudo (sudo_broker.py)
internal/askpass          lógica de sudo-app-askpass
internal/desbloqueo       lógica de apppanda-desbloqueo
internal/config           TOML ordenado + valores por defecto (load_config)
internal/core             subprocess, audit log, rutas y mimetypes con semántica de Python
internal/py, internal/pyjson  réplicas de la semántica de Python y de json.dumps
```

## Diferencias conocidas con Python

- La línea de estado del 501 dice `Not Implemented` en vez de
  `Unsupported method ('PUT')` (el cuerpo HTML es el mismo).
- Ante un 413 se descartan hasta 8 MiB del cuerpo antes de responder, para
  que el cliente alcance a leer el error en vez de recibir un RST.
- Los mensajes de error que vienen del sistema operativo imitan el formato de
  Python (`[Errno 13] Permission denied: '...'`), pero pueden variar en
  detalles; los JSON de error de validación son idénticos.
- Si un comando devuelve bytes que no son UTF-8 válido, Python fallaba con
  500; acá se reemplazan por `U+FFFD`.
