# PRODUCT.md — Panda Control

Contexto de producto para cualquier trabajo de diseño sobre la app. El sistema
visual vigente está en `DESIGN.md`.

## Qué es

Panda Control maneja uno o varios PCs con Linux desde el celular, solo por la
red privada de Tailscale (sin nube ni cuentas). La app Android habla con un
servicio que corre en cada PC.

## Quién la usa y en qué momento

Una persona técnica que administra sus propios equipos. La abre en tres
situaciones, casi siempre con una mano y por pocos segundos:

- **De un vistazo:** ¿el PC está encendido y bien? (uso, temperatura, disco).
- **Como control remoto:** desde el sillón o la cama, con el PC conectado a la
  tele: volumen, reproductor, panel táctil, abrir una app o un juego.
- **Para resolver algo:** aprobar un sudo, reiniciar un servicio, encender el
  PC a distancia, mirar un registro.

Suele usarse con poca luz (de noche, frente a la tele): los temas son oscuros
por defecto.

## Modo

**Operate.** Es una herramienta: la interfaz tiene que desaparecer detrás de
la tarea. La personalidad vive en los temas, no en inventar controles.

## Personalidad

- Directa y en confianza: tuteo, frases cortas, sin jerga de servidor en los
  títulos. Los nombres técnicos (unidad de systemd, dispositivo, chip) siguen
  visibles, pero en segundo plano.
- Con carácter propio: el tema incluido imita la pantalla de una Pokédex y los
  temas se pueden cambiar por completo (colores, letra, íconos, formas, fondo).
- Honesta con el estado: si no hay conexión o algo falló, lo dice y propone
  qué hacer.

## Principios

1. **El dato primero, en palabras.** "4 h 29 min", no "16177 s"; "Procesador",
   no "k10temp-pci-00c3"; "quedan 60 GB libres" junto al porcentaje.
2. **El color avisa, no decora.** Verde normal, naranja aviso, rojo alarma.
   Una tarjeta solo lleva borde de color si comunica un estado.
3. **Una acción, una respuesta visible.** Toda acción termina en un aviso
   flotante; lo destructivo siempre pide confirmación.
4. **Español panhispánico con tuteo.** Sin voseo ni regionalismos. Formatos de
   Chile: coma decimal, fechas día-mes-año.
5. **Los temas mandan.** Nada de colores, radios o íconos fijos en una
   pantalla: todo sale del tema activo.
6. **Liviana.** Sondea solo con la app a la vista, anima lo justo y no gasta
   batería en adornos.

## Antirreferencias

- Paneles de servidor densos tipo Grafana en una pantalla de celular.
- Estética "hacker" como disfraz: títulos en clave (`LIVE :: CPU + RAM`),
  todo en mayúsculas, emojis como íconos.
- Tarjetas de colores distintos sin significado.
