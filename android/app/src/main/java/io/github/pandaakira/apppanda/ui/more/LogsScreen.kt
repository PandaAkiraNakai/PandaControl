package io.github.pandaakira.apppanda.ui.more

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.ui.components.EmptyState
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.PolledList
import io.github.pandaakira.apppanda.ui.theme.PandaIcons

// ─── Registros del sistema (pestaña de Monitor) ──────────────────────────────

/** Prioridades de journalctl, de la más grave a la más leve. Cada una incluye
 *  a las más graves que ella. */
private val PRIORITIES = listOf(
    "crit" to "Críticos",
    "err" to "Errores",
    "warning" to "Avisos",
    "notice" to "Notables",
    "info" to "Todo",
)

@Composable
fun LogsScreen(app: PandaApp) {
    var priority by rememberSaveable { mutableStateOf("err") }
    PolledList(
        app = app, refreshKey = priority, intervalMs = 15_000, skeletons = 1,
        header = {
            item(key = "filtro") {
                Row(
                    Modifier.horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PRIORITIES.forEach { (id, label) ->
                        FilterChip(
                            selected = priority == id,
                            onClick = { priority = id },
                            label = { Text(label) },
                        )
                    }
                }
            }
        },
        fetch = { it.logs(priority = priority, n = 50) },
    ) { data ->
        if (data.output.isBlank()) {
            item {
                EmptyState(
                    "No hay registros de este nivel. Buena señal.",
                    icon = PandaIcons.checkCircle,
                )
            }
        } else {
            val entries = parseJournal(data.output)
            item(key = "salida") {
                PandaCard(title = "LO MÁS RECIENTE PRIMERO") {
                    entries.forEachIndexed { i, e ->
                        if (i > 0) {
                            HorizontalDivider(
                                color = MaterialTheme.colorScheme.outlineVariant,
                                modifier = Modifier.padding(vertical = 8.dp),
                            )
                        }
                        if (e.meta.isNotBlank()) {
                            Text(
                                e.meta,
                                style = MaterialTheme.typography.labelMedium,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        Text(
                            e.message,
                            // Monoespaciado a propósito: es salida literal del sistema.
                            style = MaterialTheme.typography.bodySmall.copy(
                                fontFamily = FontFamily.Monospace),
                            color = MaterialTheme.colorScheme.onSurface,
                        )
                    }
                }
            }
        }
    }
}

private class JournalEntry(val meta: String, val message: String)

private val JOURNAL_LINE =
    Regex("""^(\d{4})-(\d\d)-(\d\d)T(\d\d):(\d\d):\d\d\S*\s+\S+\s+([^:]+?)(?:\[\d+])?:\s?(.*)$""")

/**
 * Separa la salida de journalctl en entradas: fecha corta y programa arriba,
 * mensaje abajo. Antes salía todo en un solo bloque, con la fecha ISO completa
 * pegada a cada mensaje. Las líneas que no empiezan con fecha son continuación
 * del mensaje anterior. Devuelve las más nuevas primero.
 */
private fun parseJournal(output: String): List<JournalEntry> {
    val out = mutableListOf<JournalEntry>()
    var meta = ""
    val body = StringBuilder()
    fun flush() {
        if (body.isNotEmpty()) out += JournalEntry(meta, body.toString().trimEnd())
        body.setLength(0)
    }
    output.trimEnd().lineSequence().forEach { line ->
        val m = JOURNAL_LINE.matchEntire(line)
        if (m != null) {
            flush()
            val (_, month, day, hour, minute, source, message) = m.destructured
            meta = "$day-$month $hour:$minute  ·  ${source.trim()}"
            body.append(message)
        } else {
            if (body.isEmpty()) meta = ""
            if (body.isNotEmpty()) body.append('\n')
            body.append(line)
        }
    }
    flush()
    return out.asReversed()
}
