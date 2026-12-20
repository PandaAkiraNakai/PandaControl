package io.github.pandaakira.apppanda.ui.more

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.models.ProcessRow
import io.github.pandaakira.apppanda.ui.components.ActionResultBanner
import io.github.pandaakira.apppanda.ui.components.ConfirmDialog
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.PolledList
import io.github.pandaakira.apppanda.ui.components.fmtNum
import io.github.pandaakira.apppanda.ui.components.fmtPct
import io.github.pandaakira.apppanda.ui.components.rememberActionExecutor
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

// ─── Procesos (pestaña de Monitor) ───────────────────────────────────────────

private val SORTS = listOf("cpu" to "Más CPU", "ram" to "Más RAM")

@Composable
fun ProcessesScreen(app: PandaApp) {
    var sort by rememberSaveable { mutableStateOf("cpu") }
    var reload by remember { mutableIntStateOf(0) }
    var pending by remember { mutableStateOf<ProcessRow?>(null) }
    val api by app.repository.api.collectAsState()
    val scope = rememberCoroutineScope()
    val exec = rememberActionExecutor { api }

    PolledList(
        app = app, refreshKey = sort, reloadKey = reload, intervalMs = 8_000, skeletons = 1,
        header = {
            item(key = "orden") {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    SORTS.forEach { (id, label) ->
                        FilterChip(
                            selected = sort == id,
                            onClick = { sort = id },
                            label = { Text(label) },
                        )
                    }
                }
            }
        },
        fetch = { it.processes(sort = sort, limit = 20) },
    ) { d ->
        item(key = "tabla") {
            PandaCard(title = "LOS 20 QUE MÁS USAN") {
                Row(Modifier.fillMaxWidth().padding(bottom = 4.dp)) {
                    HeaderCell("Proceso", Modifier.weight(1f), TextAlign.Start)
                    HeaderCell("CPU", Modifier.width(CPU_W), TextAlign.End)
                    HeaderCell("RAM", Modifier.width(RAM_W), TextAlign.End)
                }
                d.rows.forEach { r ->
                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                    ProcessLine(r, enabled = !exec.busy) { pending = r }
                }
            }
        }
        item(key = "ayuda") {
            Text(
                "Toca un proceso para cerrarlo. En CPU, 100 % equivale a un núcleo completo.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(horizontal = 4.dp),
            )
        }
        item { ActionResultBanner(exec) }
    }

    pending?.let { p ->
        ConfirmDialog(
            title = "¿Cerrar ${p.comm}?",
            message = "Se le pedirá al proceso que termine (PID ${p.pid}, usuario ${p.user}). " +
                "Lo que no haya guardado se pierde.",
            confirmLabel = "Cerrar proceso",
            onConfirm = {
                exec.run("Cerrar ${p.comm}") { it.killProcess(p.pid) }
                scope.launch { delay(700); reload++ }
                pending = null
            },
            onDismiss = { pending = null },
        )
    }
}

private val CPU_W = 72.dp
private val RAM_W = 64.dp

@Composable
private fun HeaderCell(text: String, modifier: Modifier, align: TextAlign) {
    Text(
        text,
        style = MaterialTheme.typography.labelMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        textAlign = align,
        modifier = modifier,
    )
}

@Composable
private fun ProcessLine(r: ProcessRow, enabled: Boolean, onClick: () -> Unit) {
    Row(
        Modifier
            .fillMaxWidth()
            .clickable(enabled = enabled, onClickLabel = "Cerrar proceso", role = Role.Button, onClick = onClick)
            .heightIn(min = 52.dp)
            .padding(vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(
                r.comm,
                style = MaterialTheme.typography.titleSmall,
                color = MaterialTheme.colorScheme.onSurface,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                "PID ${r.pid} · ${r.user}",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Text(
            r.cpuPct.toDoubleOrNull()?.let { fmtPct(it) } ?: r.cpuPct,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurface,
            textAlign = TextAlign.End,
            maxLines = 1,
            modifier = Modifier.width(CPU_W),
        )
        Text(
            r.ramPct.toDoubleOrNull()?.let { "${fmtNum(it, 1)} %" } ?: r.ramPct,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.End,
            maxLines = 1,
            modifier = Modifier.width(RAM_W),
        )
    }
}
