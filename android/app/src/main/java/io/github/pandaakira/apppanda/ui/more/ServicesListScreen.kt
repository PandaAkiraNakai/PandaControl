package io.github.pandaakira.apppanda.ui.more

import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.ui.components.EmptyState
import io.github.pandaakira.apppanda.ui.components.ErrorCard
import io.github.pandaakira.apppanda.ui.components.pandaDeco
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.ScreenHeader
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

// ─── Servicios ───────────────────────────────────────────────────────────────

@Composable
fun ServicesListScreen(app: PandaApp) {
    val api by app.repository.api.collectAsState()
    var data by remember {
        mutableStateOf<io.github.pandaakira.apppanda.data.models.ServicesResponse?>(null)
    }
    var error by remember { mutableStateOf<String?>(null) }
    var refresh by remember { mutableStateOf(0) }
    var pending by remember {
        mutableStateOf<Pair<String, String>?>(null)  // (unit, action)
    }
    val scope = rememberCoroutineScope()
    val exec = io.github.pandaakira.apppanda.ui.components.rememberActionExecutor { api }

    LaunchedEffect(api, refresh) {
        val current = api ?: return@LaunchedEffect
        try {
            data = withContext(Dispatchers.IO) { current.services() }
            error = null
        } catch (e: Exception) {
            error = e.message ?: e::class.simpleName
        }
    }

    // Auto-refresh cada 5 s mientras la pantalla esté visible.
    io.github.pandaakira.apppanda.ui.components.TickerEffect(api, 5_000) {
        if (api != null) refresh++
    }

    LazyColumn(
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        modifier = Modifier.fillMaxSize(),
    ) {
        item { ScreenHeader("Servicios", "Programas de fondo del PC") }
        error?.let { item { ErrorCard(it) } }
        data?.let { d ->
            if (d.failed.isNotEmpty()) {
                item {
                    PandaCard(title = if (d.failed.size == 1) "1 CAÍDO" else "${d.failed.size} CAÍDOS",
                        accent = MaterialTheme.colorScheme.error, highlight = true) {
                        d.failed.forEach { unit ->
                            Text(unit,
                                style = MaterialTheme.typography.bodyMedium.copy(
                                    fontFamily = FontFamily.Monospace),
                                color = MaterialTheme.colorScheme.error,
                                modifier = Modifier.padding(vertical = 2.dp))
                        }
                    }
                }
            }
            item {
                PandaCard(title = "VIGILADOS") {
                    d.watch.forEach { row ->
                        KeyValueColored(
                            row.unit.removeSuffix(".service"), serviceStateLabel(row.state),
                            valueColor = when (row.state) {
                                "active" -> LocalPandaColors.current.green
                                "failed" -> MaterialTheme.colorScheme.error
                                "activating", "deactivating", "reloading" -> LocalPandaColors.current.orange
                                else -> MaterialTheme.colorScheme.onSurfaceVariant
                            },
                        )
                    }
                }
            }
            if (d.manageable.isNotEmpty()) {
                items(d.manageable.size) { i ->
                    val unit = d.manageable[i]
                    PandaCard(title = unit.removeSuffix(".service")) {
                        Row(
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                            modifier = Modifier.padding(top = 8.dp),
                        ) {
                            SERVICE_ACTIONS.forEach { (act, label) ->
                                androidx.compose.material3.OutlinedButton(
                                    onClick = { pending = unit to act },
                                    enabled = !exec.busy,
                                    modifier = Modifier.weight(1f),
                                    contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 8.dp),
                                ) { Text(label, maxLines = 1) }
                            }
                        }
                    }
                }
            } else {
                item {
                    Text(
                        "Para iniciar, detener o reiniciar servicios desde aquí, agrégalos " +
                            "a services.manageable en la configuración del servicio del PC.",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(horizontal = 4.dp),
                    )
                }
            }
        }
        item { io.github.pandaakira.apppanda.ui.components.ActionResultBanner(exec) }
    }

    pending?.let { (unit, act) ->
        io.github.pandaakira.apppanda.ui.components.ConfirmDialog(
            title = "¿${serviceActionLabel(act)} ${unit.removeSuffix(".service")}?",
            message = "Se ejecutará systemctl $act $unit en el PC.",
            confirmLabel = serviceActionLabel(act),
            onConfirm = {
                exec.run("${serviceActionLabel(act)} ${unit.removeSuffix(".service")}") { it.serviceAction(unit, act) }
                scope.launch { kotlinx.coroutines.delay(700); refresh++ }
                pending = null
            },
            onDismiss = { pending = null },
        )
    }
}

private val SERVICE_ACTIONS = listOf("start" to "Iniciar", "stop" to "Detener", "restart" to "Reiniciar")

private fun serviceActionLabel(act: String): String =
    SERVICE_ACTIONS.firstOrNull { it.first == act }?.second ?: act

/** Estado de systemd en palabras. */
private fun serviceStateLabel(state: String): String = when (state) {
    "active" -> "Activo"
    "inactive" -> "Detenido"
    "failed" -> "Caído"
    "activating" -> "Iniciando"
    "deactivating" -> "Deteniéndose"
    "reloading" -> "Recargando"
    else -> state
}

@Composable
private fun KeyValueColored(k: String, v: String, valueColor: Color) {
    Row(Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
        Text(
            k,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurface,
            modifier = Modifier.weight(1f),
        )
        Text(
            v,
            style = MaterialTheme.typography.bodyMedium,
            color = valueColor,
        )
    }
}
