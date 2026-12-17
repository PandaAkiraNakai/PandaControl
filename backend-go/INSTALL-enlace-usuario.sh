#!/bin/bash
# INSTALL-enlace-usuario.sh — instala el agente liviano del Enlace (modo
# enlace) como servicio de USUARIO, sin root: para un PC donde no se quiere
# el backend completo (sudo, desbloqueo, terminal...) pero sí avisos,
# notificaciones del celu, portapapeles, archivos y música.
#
#   bash INSTALL-enlace-usuario.sh [ruta/a/dist]
#
# Copia apppanda-backend y panda a ~/.local/bin, crea la config en
# ~/.config/apppanda-enlace/config.toml (solo si falta) con la IP de
# Tailscale de este PC, y activa apppanda-enlace.service (systemd --user).
# Falta aparte (root): abrir el 8890/tcp en tailscale0 y, para que `avisar`
# funcione sin sesión iniciada, `loginctl enable-linger $USER`.
set -euo pipefail

DIST="${1:-$(cd "$(dirname "$0")" && pwd)/dist}"
BIN="$HOME/.local/bin"
CONF_DIR="$HOME/.config/apppanda-enlace"
CONF="$CONF_DIR/config.toml"
STATE="$HOME/.local/state/apppanda-enlace"
UNIT_DIR="$HOME/.config/systemd/user"

for b in apppanda-backend panda; do
    [ -x "$DIST/$b" ] || { echo "falta $DIST/$b (compila primero)" >&2; exit 1; }
done
install -d "$BIN" "$CONF_DIR" "$STATE" "$UNIT_DIR"
for b in apppanda-backend panda; do
    if ! cmp -s "$DIST/$b" "$BIN/$b"; then
        install -m 0755 "$DIST/$b" "$BIN/.$b.nuevo"
        mv -f "$BIN/.$b.nuevo" "$BIN/$b"
    fi
done

if [ ! -f "$CONF" ]; then
    IP="$(tailscale ip -4 2>/dev/null | head -1)"
    [ -n "$IP" ] || { echo "no encontré la IP de Tailscale (¿tailscale up?)" >&2; exit 1; }
    LOGIN="$(tailscale whois --json "$IP" 2>/dev/null | sed -n 's/.*"LoginName": *"\([^"]*\)".*/\1/p' | head -1)"
    [ -n "$LOGIN" ] || { echo "no pude leer tu LoginName de Tailscale" >&2; exit 1; }
    cat > "$CONF" <<EOF
# Agente liviano del Enlace de Panda Control (reemplazo de KDE Connect).
# Solo atiende /api/v1/enlace/*, /api/v1/media/* y el SSE.
[modo]
enlace = true

[http]
enabled = true
host = "$IP"
port = 8890

[auth.tailscale]
enabled = true
allowed_logins = ["$LOGIN"]
whois_cache_s = 60

# Métricas en vivo para la app cada tick_publish_s (sin histórico ni alertas).
[monitor]
enabled = true
tick_publish_s = 5

[audit]
log_path = "$STATE/audit.log"

[sudo_app]
enabled = false

[terminal]
enabled = false

[enlace]
cache_dir = "$STATE/cache"
descargas = "~/Descargas"
EOF
    chmod 0600 "$CONF"
    echo "==> config creada en $CONF (host $IP, login $LOGIN)"
else
    echo "==> $CONF ya existe (no se toca)"
fi

cat > "$UNIT_DIR/apppanda-enlace.service" <<EOF
[Unit]
Description=Panda Control — Enlace con el celu (agente liviano)
After=default.target

[Service]
Type=simple
Environment=APPPANDA_CONFIG=$CONF
ExecStart=$BIN/apppanda-backend
# Socket local de panda/avisar: \$XDG_RUNTIME_DIR/apppanda/enlace.sock
RuntimeDirectory=apppanda
RuntimeDirectoryMode=0755
Restart=always
RestartSec=10

[Install]
WantedBy=default.target
EOF

systemctl --user daemon-reload
systemctl --user enable apppanda-enlace.service >/dev/null
systemctl --user restart apppanda-enlace.service
sleep 2
systemctl --user --no-pager --lines=5 status apppanda-enlace.service || true
