#!/bin/bash
# INSTALL-go.sh — instala el backend en Go (reemplazo directo del Python).
#
# Antes, como tu usuario (sin root), compila los binarios en dist/:
#     cd backend-go
#     CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o dist/ ./cmd/...
#
# Después, como root desde este directorio:
#     sudo bash INSTALL-go.sh              # instala (respalda lo anterior)
#     sudo bash INSTALL-go.sh --revertir   # vuelve al último respaldo
#
# Equivale a backend/INSTALL.sh: mismas rutas, misma unidad systemd, misma
# regla polkit, mismos directorios de estado y log. No pisa
# /etc/apppanda-backend/config.toml si ya existe y NO reinicia el servicio.
#
# Los módulos Python que haya en /usr/local/bin (http_server_panda.py,
# panda_*.py, ...) se dejan donde están: el binario Go no los usa y así el
# rollback es solo devolver los tres ejecutables respaldados.

set -euo pipefail

if [ "$(id -u)" != "0" ]; then
    echo "INSTALL-go.sh tiene que correr como root" >&2
    exit 1
fi

SRC_DIR="$(cd "$(dirname "$0")" && pwd)"
PY_DIR="$(cd "$SRC_DIR/../backend" && pwd)"
DIST="$SRC_DIR/dist"
BIN_DIR=/usr/local/bin
BACKUP_ROOT=/usr/local/lib/apppanda-backend
BINARIES=(apppanda-backend sudo-app-askpass apppanda-desbloqueo panda)

# ─── Rollback ────────────────────────────────────────────────────────────────
if [ "${1:-}" = "--revertir" ]; then
    DIR="${2:-$( (ls -1d "$BACKUP_ROOT"/respaldo-* 2>/dev/null || true) | sort | tail -1)}"
    if [ -z "$DIR" ] || [ ! -d "$DIR" ]; then
        echo "no hay respaldo en $BACKUP_ROOT" >&2
        exit 1
    fi
    echo "==> Restaurando desde $DIR"
    for b in "${BINARIES[@]}"; do
        if [ -f "$DIR/$b" ]; then
            install -m 0755 -o root -g root "$DIR/$b" "$BIN_DIR/.$b.nuevo"
            mv -f "$BIN_DIR/.$b.nuevo" "$BIN_DIR/$b"
            echo "    $BIN_DIR/$b restaurado"
        fi
    done
    systemctl daemon-reload
    echo "==> Listo. Aplica el cambio con: systemctl restart apppanda-backend"
    exit 0
fi

# ─── Usuario del servicio ────────────────────────────────────────────────────
TARGET_USER="${TARGET_USER:-${SUDO_USER:-}}"
if [ -z "$TARGET_USER" ] || [ "$TARGET_USER" = "root" ]; then
    echo "no sé para qué usuario instalar: corre con sudo desde tu usuario o define TARGET_USER" >&2
    exit 1
fi
TARGET_GROUP="$(id -gn "$TARGET_USER")"

for b in "${BINARIES[@]}"; do
    if [ ! -x "$DIST/$b" ]; then
        echo "falta $DIST/$b — compílalo primero (ver cabecera de este script)" >&2
        exit 1
    fi
done

echo "==> Origen: $SRC_DIR"
echo "==> Usuario del servicio: $TARGET_USER:$TARGET_GROUP"

# 1. Directorio de config
echo "==> Creando /etc/apppanda-backend"
install -d -m 0750 -o "$TARGET_USER" -g "$TARGET_GROUP" /etc/apppanda-backend

# 2. Respaldo de los ejecutables actuales (Python o Go anterior)
BACKUP="$BACKUP_ROOT/respaldo-$(date +%Y%m%d-%H%M%S)"
install -d -m 0755 "$BACKUP"
for b in "${BINARIES[@]}"; do
    if [ -e "$BIN_DIR/$b" ]; then
        cp -a "$BIN_DIR/$b" "$BACKUP/$b"
    fi
done
echo "==> Respaldo en $BACKUP"

# 3. Binarios Go (reemplazo atómico: sudo puede estar usando el askpass)
for b in "${BINARIES[@]}"; do
    echo "==> Instalando $BIN_DIR/$b"
    install -m 0755 -o root -g root "$DIST/$b" "$BIN_DIR/.$b.nuevo"
    mv -f "$BIN_DIR/.$b.nuevo" "$BIN_DIR/$b"
done

# 4. Unidades systemd (las mismas del backend Python)
echo "==> Instalando /etc/systemd/system/apppanda-backend.service"
sed -e "s|__TARGET_USER__|$TARGET_USER|g" \
    -e "s|__TARGET_GROUP__|$TARGET_GROUP|g" \
    "$PY_DIR/config/apppanda-backend.service" \
    > /etc/systemd/system/apppanda-backend.service
chown root:root /etc/systemd/system/apppanda-backend.service
chmod 0644 /etc/systemd/system/apppanda-backend.service

echo "==> Instalando /etc/systemd/system/apppanda-desbloqueo.service"
sed -e "s|__TARGET_USER__|$TARGET_USER|g" \
    "$PY_DIR/config/apppanda-desbloqueo.service" \
    > /etc/systemd/system/apppanda-desbloqueo.service
chown root:root /etc/systemd/system/apppanda-desbloqueo.service
chmod 0644 /etc/systemd/system/apppanda-desbloqueo.service

# 5. Regla polkit (poder + unidades permitidas)
echo "==> Instalando /etc/polkit-1/rules.d/50-apppanda-backend.rules"
sed -e "s|__TARGET_USER__|$TARGET_USER|g" \
    "$PY_DIR/config/50-apppanda-backend.rules" \
    > /etc/polkit-1/rules.d/50-apppanda-backend.rules
chown root:root /etc/polkit-1/rules.d/50-apppanda-backend.rules
chmod 0644 /etc/polkit-1/rules.d/50-apppanda-backend.rules

# 6. Estado (SQLite) y log (audit append-only)
echo "==> Creando /var/lib/apppanda-backend y /var/log/apppanda-backend"
install -d -m 0700 -o "$TARGET_USER" -g "$TARGET_GROUP" /var/lib/apppanda-backend
install -d -m 0750 -o "$TARGET_USER" -g "$TARGET_GROUP" /var/log/apppanda-backend
AUDIT="/var/log/apppanda-backend/audit.log"
if [ ! -f "$AUDIT" ]; then
    touch "$AUDIT"
    chown "$TARGET_USER:$TARGET_GROUP" "$AUDIT"
    chmod 0640 "$AUDIT"
fi
if command -v chattr >/dev/null 2>&1; then
    chattr +a "$AUDIT" 2>/dev/null || \
        echo "    (aviso: chattr +a en audit.log no se aplicó)"
fi

# 7. Config (solo si falta)
if [ ! -f /etc/apppanda-backend/config.toml ]; then
    echo "==> Instalando /etc/apppanda-backend/config.toml (EDÍTALA ANTES DE ARRANCAR)"
    install -m 0400 -o "$TARGET_USER" -g "$TARGET_GROUP" \
        "$PY_DIR/config/config.example.toml" /etc/apppanda-backend/config.toml
else
    echo "==> /etc/apppanda-backend/config.toml ya existe (no se modifica)"
fi

# 8. Carpeta de temas + ejemplos (solo si está vacía)
TARGET_HOME="$(getent passwd "$TARGET_USER" | cut -d: -f6)"
TARGET_HOME="${TARGET_HOME:-/home/$TARGET_USER}"
THEMES_DIR="$TARGET_HOME/.config/apppanda-backend/temas"
install -d -m 0755 -o "$TARGET_USER" -g "$TARGET_GROUP" \
    "$TARGET_HOME/.config" "$TARGET_HOME/.config/apppanda-backend" "$THEMES_DIR"
if [ -z "$(ls -A "$THEMES_DIR" 2>/dev/null)" ] && [ -d "$PY_DIR/config/temas" ]; then
    echo "==> Sembrando temas de ejemplo en $THEMES_DIR"
    while IFS= read -r -d '' rel; do
        rel="${rel#./}"
        install -D -m 0644 -o "$TARGET_USER" -g "$TARGET_GROUP" \
            "$PY_DIR/config/temas/$rel" "$THEMES_DIR/$rel"
    done < <(cd "$PY_DIR/config/temas" && find . -name '*.json' -print0)
fi

# 9. Recargar systemd y polkit (sin reiniciar el backend)
systemctl daemon-reload
if systemctl is-active --quiet polkit 2>/dev/null; then
    systemctl reload polkit 2>/dev/null || systemctl restart polkit 2>/dev/null || true
fi

cat <<POST

──────────────────────────────────────────────────────────────────────
Backend Go instalado. El servicio sigue corriendo la versión anterior
hasta que lo reinicies:

  systemctl restart apppanda-backend
  journalctl -fu apppanda-backend
  curl http://<host>:<puerto>/api/v1/health

Rollback (vuelve a los ejecutables respaldados en $BACKUP):

  sudo bash $SRC_DIR/INSTALL-go.sh --revertir
  sudo systemctl restart apppanda-backend
──────────────────────────────────────────────────────────────────────
POST
