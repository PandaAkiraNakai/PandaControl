package io.github.pandaakira.apppanda.ui.tasks

import io.github.pandaakira.apppanda.ui.components.fmtDate
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.models.PedidoRow
import io.github.pandaakira.apppanda.data.models.PedidosResponse
import io.github.pandaakira.apppanda.ui.components.EmptyState
import io.github.pandaakira.apppanda.ui.components.ErrorCard
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.ScreenHeader
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import io.github.pandaakira.apppanda.ui.theme.PandaIcons
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** Color por prioridad — el acento de la tarjeta. */
@Composable
private fun prioridadColor(p: String): Color = when (p) {
    "urgente" -> LocalPandaColors.current.red
    "alta" -> LocalPandaColors.current.orange
    "normal" -> LocalPandaColors.current.cyan
    else -> MaterialTheme.colorScheme.onSurfaceVariant
}

/** Color por estado — para el badge. */
@Composable
private fun estadoColor(e: String): Color = when (e) {
    "en_progreso" -> LocalPandaColors.current.yellow
    "pendiente" -> LocalPandaColors.current.cyan
    "hecho" -> LocalPandaColors.current.green
    else -> MaterialTheme.colorScheme.onSurfaceVariant
}

@Composable
fun PedidosScreen(app: PandaApp) {
    val api by app.repository.api.collectAsState()
    var data by remember { mutableStateOf<PedidosResponse?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var verHechos by remember { mutableStateOf(false) }

    io.github.pandaakira.apppanda.ui.components.PollingEffect(
        api = api, key = verHechos, intervalMs = 20_000,
        onResult = { data = it }, onError = { error = it },
    ) { it.pedidos(verHechos) }

    val pedidos = data?.pedidos ?: emptyList()

    LazyColumn(
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        modifier = Modifier.fillMaxSize(),
    ) {
        item {
            ScreenHeader(
                "Pedidos",
                data?.let { "${it.total} ${if (verHechos) "en total" else "por hacer"}" }
                    ?: "Lo que tienes pendiente",
            )
        }

        item {
            FilterChip(
                selected = verHechos,
                onClick = { verHechos = !verHechos },
                label = { Text("Ver también hechos y cancelados") },
            )
        }

        error?.let { item { ErrorCard(it) } }
        data?.error?.let { item { ErrorCard(it) } }

        if (data != null && pedidos.isEmpty()) {
            item {
                EmptyState(
                    if (verHechos) "Todavía no hay ningún pedido."
                    else "No tienes pedidos pendientes.",
                    icon = io.github.pandaakira.apppanda.ui.theme.PandaIcons.checkCircle,
                )
            }
        }

        items(pedidos, key = { it.id }) { p -> PedidoCard(p) }
    }
}

@Composable
private fun PedidoCard(p: PedidoRow) {
    var expanded by remember { mutableStateOf(false) }
    val accent = prioridadColor(p.prioridad)
    val tachado = p.estado == "hecho" || p.estado == "cancelado"

    PandaCard(
        title = "${p.prioridad.uppercase()} · ${p.estado.replace('_', ' ').uppercase()}",
        accent = if (tachado) estadoColor(p.estado) else accent,
        modifier = Modifier.clickable(
            onClickLabel = if (expanded) "Ver menos" else "Ver más",
        ) { expanded = !expanded },
        trailing = {
            if (p.vence.isNotBlank()) {
                Text(
                    "Vence ${fmtDate(p.vence)}",
                    style = MaterialTheme.typography.labelMedium,
                    color = LocalPandaColors.current.orange,
                )
            }
        },
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                p.titulo,
                style = MaterialTheme.typography.titleMedium,
                color = if (tachado) MaterialTheme.colorScheme.onSurfaceVariant
                        else MaterialTheme.colorScheme.onSurface,
                modifier = Modifier.weight(1f),
            )
        }

        if (p.detalle.isNotBlank()) {
            Spacer(Modifier.height(4.dp))
            Text(
                p.detalle,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = if (expanded) Int.MAX_VALUE else 2,
            )
        }

        AnimatedVisibility(visible = expanded) {
            Column {
                if (p.notas.isNotBlank()) {
                    Spacer(Modifier.height(8.dp))
                    Text(
                        "Notas: ${p.notas}",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurface,
                    )
                }
                Spacer(Modifier.height(8.dp))
                Text(
                    "Creado ${fmtDate(p.creado)} · actualizado ${fmtDate(p.actualizado)}" +
                        if (p.completado.isNotBlank()) " · hecho ${fmtDate(p.completado)}" else "",
                    // Fechas: sin el espaciado de los rótulos en mayúsculas.
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}
