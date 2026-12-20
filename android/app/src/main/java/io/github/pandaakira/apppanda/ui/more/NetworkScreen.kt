package io.github.pandaakira.apppanda.ui.more

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.ui.components.EmptyState
import io.github.pandaakira.apppanda.ui.components.NetKind
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.RemoteScreen
import io.github.pandaakira.apppanda.ui.components.StatusPill
import io.github.pandaakira.apppanda.ui.components.netKind
import io.github.pandaakira.apppanda.ui.components.netLabel
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import io.github.pandaakira.apppanda.ui.theme.PandaIcons

// ─── Red local: lo que el PC ve a su alrededor ───────────────────────────────

@Composable
fun NetworkScreen(app: PandaApp) = RemoteScreen(
    app = app,
    title = "Red local",
    subtitle = "Equipos que el PC ve en su red",
    fetch = { it.netNeighbors() },
) { data ->
    item(key = "router") {
        PandaCard(title = "ROUTER") {
            Text(
                data.gateway.ifBlank { "No detectado" },
                style = MaterialTheme.typography.titleLarge,
                color = MaterialTheme.colorScheme.onSurface,
            )
        }
    }
    // Primero los equipos de la red de la casa (en línea arriba); los
    // contenedores y máquinas virtuales van aparte.
    val order = listOf("REACHABLE", "DELAY", "PROBE", "STALE", "PERMANENT")
    val sorted = data.neighbors.sortedBy { n -> order.indexOf(n.state).let { if (it < 0) 99 else it } }
    val (virtual, real) = sorted.partition { netKind(it.dev) == NetKind.Virtual }
    if (data.neighbors.isEmpty()) {
        item { EmptyState("El PC no ve otros equipos en su red.", icon = PandaIcons.lan) }
    }
    listOf("EQUIPOS EN LA RED" to real, "CONTENEDORES Y MÁQUINAS VIRTUALES" to virtual)
        .filter { it.second.isNotEmpty() }
        .forEach { (title, list) ->
            item(key = title) {
                PandaCard(title = "${list.size} $title") {
                    list.forEachIndexed { i, n ->
                        if (i > 0) HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                        Row(
                            Modifier.fillMaxWidth().padding(vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f)) {
                                Text(
                                    n.ip,
                                    style = MaterialTheme.typography.titleSmall,
                                    color = MaterialTheme.colorScheme.onSurface,
                                )
                                Text(
                                    listOf(n.mac, "${netLabel(n.dev)} (${n.dev})")
                                        .filter { it.isNotBlank() }.joinToString("  ·  "),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            StatusPill(
                                neighborState(n.state),
                                when (n.state) {
                                    "REACHABLE", "PERMANENT" -> LocalPandaColors.current.green
                                    "STALE", "DELAY", "PROBE" -> LocalPandaColors.current.yellow
                                    else -> MaterialTheme.colorScheme.onSurfaceVariant
                                },
                            )
                        }
                    }
                }
            }
        }
}

/** Estado del vecino (tabla ARP/NDP del kernel) en palabras. */
private fun neighborState(state: String): String = when (state) {
    "REACHABLE" -> "En línea"
    "STALE" -> "Visto hace poco"
    "DELAY", "PROBE" -> "Comprobando"
    "FAILED", "INCOMPLETE" -> "Sin respuesta"
    "PERMANENT" -> "Fijo"
    else -> state.lowercase().replaceFirstChar { it.uppercase() }
}
