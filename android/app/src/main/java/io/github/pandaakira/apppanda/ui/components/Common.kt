package io.github.pandaakira.apppanda.ui.components

import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import io.github.pandaakira.apppanda.ui.theme.LocalPandaShapes
import io.github.pandaakira.apppanda.ui.theme.PandaIcons

/**
 * Acción "volver" de la pantalla actual. La provee AppNav en las pantallas a
 * las que se llega desde una pestaña; en las pestañas es `null` y
 * [ScreenHeader] no dibuja la flecha.
 */
val LocalBackAction = staticCompositionLocalOf<(() -> Unit)?> { null }

/** Nivel de un dato medido: decide el color con que se muestra. */
enum class Level { Ok, Warn, Crit }

/** Nivel de un valor según sus umbrales de aviso y de alarma. */
fun levelOf(value: Double, warnAt: Double, critAt: Double): Level = when {
    value >= critAt -> Level.Crit
    value >= warnAt -> Level.Warn
    else -> Level.Ok
}

/** Color de un nivel: verde normal, naranja aviso, rojo alarma. */
@Composable
fun levelColor(level: Level): Color = when (level) {
    Level.Ok -> LocalPandaColors.current.green
    Level.Warn -> LocalPandaColors.current.orange
    Level.Crit -> LocalPandaColors.current.red
}

/**
 * Superficie de tarjeta del tema: esquinas, fondo y borde. El borde es neutro
 * salvo que se pase [accent], que se reserva para ESTADOS (error, aviso,
 * activo): si todas las tarjetas llevan un color distinto, el color deja de
 * avisar algo. Con `border = 0` en el tema no se dibuja borde.
 */
@Composable
fun Modifier.pandaSurface(accent: Color? = null): Modifier {
    val shapes = LocalPandaShapes.current
    val shape = remember(shapes.corner) { RoundedCornerShape(shapes.corner) }
    val base = clip(shape).background(MaterialTheme.colorScheme.surface)
    return when {
        accent != null ->
            base.border(shapes.border.coerceAtLeast(1.dp), accent.copy(alpha = 0.60f), shape)
        shapes.border > 0.dp ->
            base.border(shapes.border, MaterialTheme.colorScheme.outlineVariant, shape)
        else -> base
    }
}

/**
 * Tarjeta con rótulo. [accent] colorea el rótulo; el borde solo toma ese color
 * con [highlight], para tarjetas que comunican un estado.
 */
@Composable
fun PandaCard(
    title: String,
    accent: Color = MaterialTheme.colorScheme.primary,
    modifier: Modifier = Modifier,
    highlight: Boolean = false,
    trailing: (@Composable () -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    Column(
        modifier = modifier
            .fillMaxWidth()
            .pandaSurface(if (highlight) accent else null)
            .padding(16.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                text = pandaDeco(title),
                style = MaterialTheme.typography.labelSmall,
                color = accent,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f).semantics { heading() },
            )
            trailing?.invoke()
        }
        Spacer(Modifier.height(6.dp))
        content()
    }
}

/**
 * Medidor: etiqueta, valor y barra. El valor va sin decimales y la barra se
 * anima entre lecturas. La barra es verde mientras todo esté normal y pasa a
 * naranja y rojo al cruzar [warnAt] y [critAt] (fracciones de [max]); el
 * número solo se colorea cuando hay algo que mirar.
 */
@Composable
fun StatBar(
    label: String,
    value: Double,
    max: Double = 100.0,
    suffix: String = "%",
    modifier: Modifier = Modifier,
    detail: String? = null,
    valueText: String? = null,
    warnAt: Double = 0.70,
    critAt: Double = 0.90,
) {
    val pct = if (max > 0) (value / max).coerceIn(0.0, 1.0).toFloat() else 0f
    val level = levelOf(pct.toDouble(), warnAt, critAt)
    val color = levelColor(level)
    val shown = valueText ?: if (suffix == "%") fmtPct(value) else "${fmtNum(value, 1)} $suffix"
    val animated by animateFloatAsState(
        targetValue = pct,
        animationSpec = tween(durationMillis = 450, easing = FastOutSlowInEasing),
        label = "medidor",
    )
    Column(
        modifier
            .fillMaxWidth()
            .padding(top = 6.dp)
            .clearAndSetSemantics {
                contentDescription = listOfNotNull(label, shown, detail).joinToString(", ")
            },
    ) {
        Row(verticalAlignment = Alignment.Bottom) {
            Text(
                label,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurface,
                modifier = Modifier.weight(1f),
            )
            Text(
                shown,
                style = MaterialTheme.typography.titleMedium,
                color = if (level == Level.Ok) MaterialTheme.colorScheme.onSurface else color,
            )
        }
        Spacer(Modifier.height(6.dp))
        LinearProgressIndicator(
            progress = { animated },
            modifier = Modifier.fillMaxWidth().height(6.dp),
            color = color,
            trackColor = MaterialTheme.colorScheme.surfaceVariant,
            strokeCap = StrokeCap.Round,
            gapSize = 0.dp,
            drawStopIndicator = {},
        )
        detail?.let {
            Spacer(Modifier.height(4.dp))
            Text(
                it,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

/** Par dato–valor en una línea. El valor se alinea a la derecha y, si es muy
 *  largo, baja a dos líneas en vez de empujar la etiqueta fuera. */
@Composable
fun KeyValue(
    k: String,
    v: String,
    modifier: Modifier = Modifier,
    valueColor: Color = MaterialTheme.colorScheme.onSurface,
) {
    Row(modifier.fillMaxWidth().padding(vertical = 3.dp)) {
        Text(
            k,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f),
        )
        Spacer(Modifier.width(12.dp))
        Text(
            v,
            style = MaterialTheme.typography.bodyMedium,
            color = valueColor,
            textAlign = TextAlign.End,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.widthIn(max = 220.dp),
        )
    }
}

/** Dato destacado en dos pisos: rótulo chico arriba, valor grande abajo. */
@Composable
fun MiniStat(
    label: String,
    value: String,
    modifier: Modifier = Modifier,
    color: Color = MaterialTheme.colorScheme.onSurface,
) {
    Column(modifier.clearAndSetSemantics { contentDescription = "$label, $value" }) {
        Text(
            label,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Text(value, style = MaterialTheme.typography.titleLarge, color = color)
    }
}

/** Estado en una palabra con su punto de color ("Conectado", "Activo"). */
@Composable
fun StatusPill(text: String, color: Color, modifier: Modifier = Modifier) {
    Row(modifier, verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(8.dp).clip(CircleShape).background(color))
        Spacer(Modifier.width(6.dp))
        Text(text, style = MaterialTheme.typography.labelMedium, color = color, maxLines = 1)
    }
}

/** Ícono sobre un cuadro teñido con su propio color. */
@Composable
fun IconBadge(icon: ImageVector, tint: Color, modifier: Modifier = Modifier, size: Dp = 40.dp) {
    val corner = LocalPandaShapes.current.cornerSmall.coerceAtMost(12.dp)
    Box(
        modifier
            .size(size)
            .clip(RoundedCornerShape(corner))
            .background(tint.copy(alpha = 0.14f)),
        contentAlignment = Alignment.Center,
    ) {
        Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(size * 0.55f))
    }
}

/** Fila que lleva a otra pantalla: ícono, nombre, para qué sirve y flecha. */
@Composable
fun NavRow(
    icon: ImageVector,
    title: String,
    subtitle: String? = null,
    tint: Color = MaterialTheme.colorScheme.primary,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    Row(
        modifier
            .fillMaxWidth()
            .pandaSurface()
            .clickable(onClick = onClick)
            .heightIn(min = 64.dp)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        IconBadge(icon, tint)
        Spacer(Modifier.width(14.dp))
        Column(Modifier.weight(1f)) {
            Text(
                title,
                style = MaterialTheme.typography.titleMedium,
                color = MaterialTheme.colorScheme.onSurface,
            )
            subtitle?.let {
                Text(
                    it,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        Icon(
            PandaIcons.chevronRight,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

/** Rótulo de sección entre grupos de tarjetas. */
@Composable
fun SectionLabel(text: String, modifier: Modifier = Modifier) {
    Text(
        pandaDeco(text),
        style = MaterialTheme.typography.labelSmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = modifier.padding(top = 8.dp, bottom = 2.dp).semantics { heading() },
    )
}

/** Pantalla o lista sin nada que mostrar: qué falta y, si se puede, qué hacer. */
@Composable
fun EmptyState(
    message: String,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
) {
    Column(
        modifier = modifier.fillMaxWidth().padding(horizontal = 24.dp, vertical = 28.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        icon?.let {
            Icon(
                it,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(32.dp),
            )
        }
        Text(
            message,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
        )
    }
}

/**
 * Error de carga. Muestra primero qué pasó en palabras (ver [friendlyError]) y
 * debajo el detalle técnico, que sigue sirviendo para diagnosticar.
 */
@Composable
fun ErrorCard(msg: String, onRetry: (() -> Unit)? = null) {
    val error = MaterialTheme.colorScheme.error
    val friendly = remember(msg) { friendlyError(msg) }
    Column(
        Modifier.fillMaxWidth().pandaSurface(error).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(
                PandaIcons.errorOutline, contentDescription = null, tint = error,
                modifier = Modifier.size(20.dp),
            )
            Spacer(Modifier.width(8.dp))
            Text(
                "No se pudo completar",
                style = MaterialTheme.typography.titleSmall,
                color = error,
            )
        }
        Text(
            friendly ?: msg.take(400),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurface,
        )
        if (friendly != null) {
            Text(
                msg.take(200),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 3,
                overflow = TextOverflow.Ellipsis,
            )
        }
        onRetry?.let {
            TextButton(onClick = it, modifier = Modifier.align(Alignment.End)) {
                Text("Reintentar")
            }
        }
    }
}

/**
 * Esqueleto de una tarjeta mientras llega la primera respuesta: ocupa el lugar
 * del contenido para que la pantalla no salte al cargar.
 */
@Composable
fun LoadingCard(lines: Int = 3, modifier: Modifier = Modifier) {
    val pulse = rememberInfiniteTransition(label = "cargando").animateFloat(
        initialValue = 0.35f,
        targetValue = 0.85f,
        animationSpec = infiniteRepeatable(tween(850), RepeatMode.Reverse),
        label = "pulso",
    )
    val bone = MaterialTheme.colorScheme.surfaceVariant
    Box(
        modifier
            .fillMaxWidth()
            .pandaSurface()
            .padding(16.dp)
            .clearAndSetSemantics { contentDescription = "Cargando" },
    ) {
        Column(
            // El pulso se lee en la capa: anima sin recomponer.
            Modifier.graphicsLayer { alpha = pulse.value },
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Box(Modifier.fillMaxWidth(0.32f).height(10.dp).clip(CircleShape).background(bone))
            repeat(lines) { i ->
                Box(
                    Modifier
                        .fillMaxWidth(if (i % 2 == 0) 1f else 0.72f)
                        .height(14.dp)
                        .clip(CircleShape)
                        .background(bone),
                )
            }
        }
    }
}

/** Título de pantalla. En las pantallas secundarias lleva la flecha de volver
 *  (ver [LocalBackAction]); [actions] son los botones del lado derecho. */
@Composable
fun ScreenHeader(
    title: String,
    subtitle: String? = null,
    actions: @Composable RowScope.() -> Unit = {},
) {
    val back = LocalBackAction.current
    Row(
        Modifier.fillMaxWidth().padding(bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (back != null) {
            // El botón mide 48 dp; se corre para que la flecha quede alineada
            // con el borde del contenido.
            Box(Modifier.size(width = 40.dp, height = 48.dp)) {
                IconButton(onClick = back, modifier = Modifier.offset(x = (-12).dp)) {
                    Icon(
                        PandaIcons.arrowBack,
                        contentDescription = "Volver",
                        tint = MaterialTheme.colorScheme.onSurface,
                    )
                }
            }
        }
        Column(Modifier.weight(1f)) {
            Text(
                // Con la flecha de volver delante, el prefijo del tema sobra.
                text = if (back != null) title else pandaDeco(title),
                style = MaterialTheme.typography.headlineMedium,
                color = MaterialTheme.colorScheme.primary,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.semantics { heading() },
            )
            subtitle?.let {
                Text(
                    it,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        actions()
    }
}
