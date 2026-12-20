package io.github.pandaakira.apppanda.ui.trends

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.models.MetricRow
import io.github.pandaakira.apppanda.ui.components.EmptyState
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.PolledList
import io.github.pandaakira.apppanda.ui.components.fmtClock
import io.github.pandaakira.apppanda.ui.components.fmtPct
import io.github.pandaakira.apppanda.ui.components.fmtTemp
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import io.github.pandaakira.apppanda.ui.theme.PandaIcons
import kotlin.math.ceil

// ─── Histórico (pestaña de Monitor) ──────────────────────────────────────────

private val RANGES = listOf("1h" to "1 hora", "6h" to "6 horas", "24h" to "24 horas")

private class Series(
    val label: String,
    val color: Color,
    val extract: (MetricRow) -> Double?,
)

@Composable
fun TrendsScreen(app: PandaApp) {
    var range by rememberSaveable { mutableStateOf("1h") }
    val colors = LocalPandaColors.current

    PolledList(
        app = app, refreshKey = range, intervalMs = 30_000, skeletons = 2,
        header = {
            item(key = "rango") {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    RANGES.forEach { (id, label) ->
                        FilterChip(
                            selected = range == id,
                            onClick = { range = id },
                            label = { Text(label) },
                        )
                    }
                }
            }
        },
        fetch = { it.metrics(range) },
    ) { data ->
        val rows = data.rows
        if (rows.size < 2) {
            item {
                EmptyState(
                    "Todavía no hay historial suficiente. El PC guarda una lectura por minuto.",
                    icon = PandaIcons.history,
                )
            }
        } else {
            item(key = "uso") {
                PandaCard(title = "USO") {
                    Chart(
                        rows = rows,
                        series = listOf(
                            Series("CPU", colors.yellow) { it.cpuPct },
                            Series("RAM", colors.cyan) { it.ramPct },
                            Series("GPU", colors.magenta) { it.gpuPct },
                            Series("Disco", colors.green) { it.diskPct },
                        ),
                        yMax = 100.0,
                        format = ::fmtPct,
                    )
                }
            }
            item(key = "temperatura") {
                PandaCard(title = "TEMPERATURA") {
                    Chart(
                        rows = rows,
                        series = listOf(
                            Series("CPU", colors.yellow) { it.cpuTemp },
                            Series("GPU", colors.magenta) { it.gpuTemp },
                        ),
                        yMax = maxTemp(rows),
                        format = ::fmtTemp,
                    )
                }
            }
        }
    }
}

/**
 * Gráfico de líneas con su escala (eje vertical, hora de inicio y "ahora") y
 * una tabla que hace de leyenda: cada serie con su valor actual y su máximo
 * del período, para no tener que leerlos a ojo de la curva.
 */
@Composable
private fun Chart(
    rows: List<MetricRow>,
    series: List<Series>,
    yMax: Double,
    format: (Double) -> String,
) {
    val present = series.filter { s -> rows.any { s.extract(it) != null } }
    val grid = MaterialTheme.colorScheme.outlineVariant
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    val small = MaterialTheme.typography.bodySmall
    val summary = present.joinToString(". ") { s ->
        val values = rows.mapNotNull(s.extract)
        "${s.label}: ahora ${format(values.last())}, máximo ${format(values.max())}"
    }

    Column(Modifier.fillMaxWidth().clearAndSetSemantics { contentDescription = summary }) {
        Row(Modifier.fillMaxWidth().height(168.dp).padding(top = 4.dp)) {
            // Escala vertical: máximo, mitad y cero, alineados con la grilla.
            Column(
                Modifier.width(44.dp).fillMaxHeight(),
                verticalArrangement = Arrangement.SpaceBetween,
                horizontalAlignment = Alignment.End,
            ) {
                Text(format(yMax), style = small, color = muted)
                Text(format(yMax / 2), style = small, color = muted)
                Text(format(0.0), style = small, color = muted)
            }
            Spacer(Modifier.width(8.dp))
            Spacer(
                Modifier
                    .weight(1f)
                    .fillMaxHeight()
                    // Medio renglón arriba y abajo: la grilla cae al centro de
                    // las cifras de la escala.
                    .padding(vertical = 8.dp)
                    // Los trazos se arman una sola vez por tanda de datos, no
                    // en cada cuadro de dibujo.
                    .drawWithCache {
                        val w = size.width
                        val h = size.height
                        val tsMin = rows.first().ts
                        val span = (rows.last().ts - tsMin).coerceAtLeast(1).toFloat()
                        val paths = present.map { s ->
                            val path = Path()
                            var started = false
                            rows.forEach { r ->
                                val v = s.extract(r) ?: return@forEach
                                val x = (r.ts - tsMin) / span * w
                                val y = h - (v / yMax).toFloat().coerceIn(0f, 1f) * h
                                if (started) path.lineTo(x, y) else { path.moveTo(x, y); started = true }
                            }
                            path to s.color
                        }
                        val stroke = Stroke(
                            width = 2.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round,
                        )
                        onDrawBehind {
                            for (i in 0..2) {
                                val y = h * i / 2f
                                drawLine(grid, Offset(0f, y), Offset(w, y), strokeWidth = 1.dp.toPx())
                            }
                            paths.forEach { (path, color) -> drawPath(path, color, style = stroke) }
                        }
                    },
            )
        }
        Row(Modifier.fillMaxWidth().padding(start = 52.dp, top = 2.dp)) {
            Text(fmtClock(rows.first().ts), style = small, color = muted)
            Spacer(Modifier.weight(1f))
            Text("ahora", style = small, color = muted)
        }

        Spacer(Modifier.height(12.dp))
        Row(Modifier.fillMaxWidth()) {
            Spacer(Modifier.weight(1f))
            Text("Ahora", style = small, color = muted, textAlign = TextAlign.End,
                modifier = Modifier.width(VALUE_W))
            Text("Máximo", style = small, color = muted, textAlign = TextAlign.End,
                modifier = Modifier.width(VALUE_W))
        }
        present.forEach { s ->
            val values = rows.mapNotNull(s.extract)
            Row(
                Modifier.fillMaxWidth().padding(vertical = 3.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(Modifier.size(10.dp).clip(CircleShape).background(s.color))
                Spacer(Modifier.width(8.dp))
                Text(
                    s.label,
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurface,
                    modifier = Modifier.weight(1f),
                )
                Text(
                    format(values.last()),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurface,
                    textAlign = TextAlign.End,
                    modifier = Modifier.width(VALUE_W),
                )
                Text(
                    format(values.max()),
                    style = MaterialTheme.typography.bodyMedium,
                    color = muted,
                    textAlign = TextAlign.End,
                    modifier = Modifier.width(VALUE_W),
                )
            }
        }
    }
}

private val VALUE_W = 76.dp

/** Tope del eje de temperatura: el máximo medido, redondeado hacia arriba a
 *  la veintena, para que la mitad de la escala sea un número redondo. */
private fun maxTemp(rows: List<MetricRow>): Double {
    val max = rows.maxOfOrNull { maxOf(it.cpuTemp ?: 0.0, it.gpuTemp ?: 0.0) } ?: 0.0
    return (ceil((max + 5) / 20.0) * 20.0).coerceAtLeast(60.0)
}
