# DESIGN.md — sistema visual de Panda Control (app Android)

Kotlin + Jetpack Compose + Material 3. Todo el código de interfaz vive en
`android/app/src/main/java/io/github/pandaakira/apppanda/ui/`. Este documento
describe el sistema vigente; el porqué del producto está en `PRODUCT.md`.

## 1. Temas

Un tema define colores, letra, estilo de íconos, radio de esquinas, grosor de
borde, fondo y prefijo de titulares. Se cargan en vivo desde una carpeta del PC
(esquema JSON en el README) y hay uno incluido, **Pokédex Gen I**.

| Qué | Dónde | Cómo se usa |
|---|---|---|
| Paleta (11 colores) | `theme/Theme.kt` · `PandaPalette` | `LocalPandaColors.current.x` |
| Roles de Material | `Theme.kt` · `toColorScheme()` | `MaterialTheme.colorScheme.x` |
| Formas | `PandaShapes` | `LocalPandaShapes.current.{corner,cornerSmall,border}` |
| Tipografía | `theme/Type.kt` | `MaterialTheme.typography.x` |
| Íconos | `theme/PandaIcons.kt` | `PandaIcons.x` (sigue el estilo del tema) |
| Prefijo de titulares | `components/Chrome.kt` | `pandaDeco("TÍTULO")` |

Reglas:

- **Nunca** un `Color(0x…)`, un `RoundedCornerShape(n.dp)` suelto ni un
  `Icons.Outlined.X` en una pantalla. Un ícono nuevo se agrega a `PandaIcons`.
- `toColorScheme()` llena **todos** los roles de Material a partir de la
  paleta (contenedores, contornos, superficies elevadas). Si un componente de
  Material sale lila, falta mapear su rol ahí, no pintarlo a mano.
- El texto sobre un acento se elige por contraste (`on(color)`), no se asume
  blanco ni negro.
- Los temas pueden ser claros: la barra de estado sigue al fondo del tema
  (`PandaPalette.isDark`), no al modo del sistema.
- `LocalContentColor` se provee en `PandaControlTheme`; no hay un `Surface`
  raíz porque el fondo lo pinta `ThemedBackground`.

## 2. Color con significado

| Color | Significa | Ejemplos |
|---|---|---|
| `green` | normal, activo, conectado | barra de uso bajo 70 %, "En marcha" |
| `orange` | aviso | uso 70–90 %, disco sobre 80 %, vencimientos |
| `red` / `error` | alarma, destructivo | uso sobre 90 %, "Apagar", errores |
| `yellow` (primario) | marca y acción principal | títulos, botón principal, pestaña activa |
| `cyan`, `magenta` | identidad de un ícono o una serie | baldosas de Sistema, líneas del gráfico |

- Los umbrales viven en `components/Common.kt` (`levelOf`, `levelColor`) y, por
  tipo de sensor, en `components/DataNames.kt`.
- En un medidor la **barra** siempre lleva el color del nivel; el **número**
  solo se colorea en aviso o alarma.
- Borde de tarjeta: neutro (`outlineVariant`). Solo las tarjetas de estado
  usan `highlight = true` (error, atención, activo).

## 3. Tipografía

Escala de Material completa en `Type.kt`, con interlineado propio y cifras
tabulares (`tnum`) en todos los estilos.

| Rol | Uso |
|---|---|
| `headlineLarge` | nombre del PC en Inicio |
| `headlineMedium` | título de pantalla (`ScreenHeader`) |
| `titleLarge` | valor destacado (`MiniStat`) |
| `titleMedium` / `titleSmall` | nombre de un elemento, valor de un medidor |
| `bodyMedium` | texto y pares dato–valor |
| `bodySmall` | descripciones, ayudas, dato técnico secundario |
| `labelSmall` | rótulo de tarjeta, en MAYÚSCULAS |
| `labelMedium` | pestañas, estados, encabezados de columna |

- Títulos de pantalla en minúsculas normales ("Energía"); solo los rótulos de
  tarjeta van en mayúsculas.
- Monoespaciado explícito (`FontFamily.Monospace`) solo para salida literal
  del sistema: registros, comandos, terminal.
- Mínimo 11 sp. Todo en `sp`: la app se prueba con la letra del sistema al
  130 %.

## 4. Componentes (`ui/components/`)

| Componente | Para qué |
|---|---|
| `ScreenHeader(title, subtitle, actions)` | título de pantalla; pone sola la flecha de volver en pantallas secundarias (`LocalBackAction`) |
| `PandaCard(title, accent, highlight, trailing)` | tarjeta con rótulo |
| `Modifier.pandaSurface(accent?)` | la misma superficie para baldosas y filas propias |
| `StatBar(label, value, detail)` | medidor con barra animada y nivel |
| `KeyValue(k, v, valueColor)` | par dato–valor |
| `MiniStat(label, value)` | dato destacado en dos pisos |
| `StatusPill(text, color)` | estado con punto de color |
| `NavRow(icon, title, subtitle)` | fila que lleva a otra pantalla |
| `IconBadge(icon, tint)` | ícono sobre cuadro teñido |
| `SectionLabel(text)` | rótulo entre grupos |
| `EmptyState(message, icon)` | lista vacía: qué falta y qué hacer |
| `ErrorCard(msg)` | error en palabras + detalle técnico |
| `LoadingCard(lines)` | esqueleto mientras llega la primera respuesta |
| `PolledList` / `RemoteScreen` | lista con sondeo que resuelve sin PC, cargando, error y contenido |
| `ConfirmDialog` | confirmación de acciones destructivas |
| `rememberActionExecutor` + `Feedback` | ejecuta una acción y avisa el resultado en un aviso flotante |

- Formatos de datos: `components/Format.kt` (`fmtPct`, `fmtTemp`, `fmtGb`,
  `fmtRate`, `fmtDuration`, `fmtDate`, `friendlyError`). Ningún `"%.1f"` suelto
  en una pantalla.
- Nombres legibles: `components/DataNames.kt` (discos, interfaces de red,
  sensores). El nombre técnico se muestra al lado, en `bodySmall`.
- Espaciado: 16 dp de margen de pantalla, 12 dp entre tarjetas, 16 dp de
  relleno interior, 6–8 dp entre filas de una tarjeta.
- Zonas táctiles de 48 dp como mínimo.

## 5. Navegación

- Barra inferior con cinco pestañas: Inicio, Monitor, Rápido, Control, Sistema.
- Las pantallas secundarias no muestran la barra: llevan flecha de volver y
  responden al gesto Atrás del sistema.
- Cambio de pantalla con fundido corto (180 ms). Sin secuencias de entrada.
- Control lista sus herramientas en filas con descripción; Sistema las agrupa
  por propósito en baldosas (una columna si la letra del sistema supera 115 %).

## 6. Movimiento y rendimiento

- Solo se anima lo que cambia de estado: barras de medidores (450 ms), pulso
  del esqueleto de carga, aparición de avisos.
- Los fondos animados (`ui/themes/`) se dibujan en capas propias
  (`graphicsLayer`), a ~30 cuadros por segundo y por lotes (`drawPoints`), y
  se detienen si el sistema tiene las animaciones quitadas.
- El sondeo (`PollingEffect`) se pausa con la app en segundo plano. Lo que
  cambia lento (discos, servicios) se consulta cada 30–60 s.
- El estado en vivo (últimas métricas, actividad reciente) vive en
  `PandaRepository`, no en la pantalla, para que no se pierda ni parpadee al
  cambiar de pestaña.

## 7. Texto

- Español panhispánico con tuteo; nunca voseo.
- Los botones nombran su acción ("Instalar las 24 actualizaciones"), los
  diálogos preguntan qué va a pasar y qué se puede perder.
- Sin emojis ni flechas Unicode como íconos: todo ícono sale de `PandaIcons`.
- Números con coma decimal y espacio antes de la unidad ("51 %", "71 °C",
  "2,4 MB/s"); fechas día-mes-año.
