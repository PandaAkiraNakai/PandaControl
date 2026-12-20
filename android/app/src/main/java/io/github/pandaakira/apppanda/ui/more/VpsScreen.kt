package io.github.pandaakira.apppanda.ui.more

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.PandaApi
import io.github.pandaakira.apppanda.data.models.VpsHostEntry
import io.github.pandaakira.apppanda.data.models.VpsInfo
import io.github.pandaakira.apppanda.data.models.VpsSummary
import io.github.pandaakira.apppanda.ui.components.EmptyState
import io.github.pandaakira.apppanda.ui.components.ErrorCard
import io.github.pandaakira.apppanda.ui.components.KeyValue
import io.github.pandaakira.apppanda.ui.components.LoadingCard
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.PollingEffect
import io.github.pandaakira.apppanda.ui.components.ScreenHeader
import io.github.pandaakira.apppanda.ui.components.StatBar
import io.github.pandaakira.apppanda.ui.components.StatusPill
import io.github.pandaakira.apppanda.ui.components.fmtDuration
import io.github.pandaakira.apppanda.ui.components.fmtGb
import io.github.pandaakira.apppanda.ui.components.fmtGbOf
import io.github.pandaakira.apppanda.ui.components.fmtNum
import io.github.pandaakira.apppanda.ui.components.friendlyError
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import io.github.pandaakira.apppanda.ui.theme.PandaIcons
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

// ─── Servidores: el estado de cada VPS, consultado por SSH desde el PC ───────

/**
 * Una tarjeta por servidor, todas a la vista: cada una se consulta por su
 * cuenta (el PC entra por SSH y lee el estado), así una que tarda o no
 * responde no frena a las demás. No se sondea en segundo plano: abrir una
 * conexión SSH por servidor cada pocos segundos sería un gasto sin sentido.
 * Los datos son de cuando se abrió la pantalla; el botón de arriba los
 * vuelve a pedir.
 */
@Composable
fun VpsScreen(app: PandaApp) {
    val api by app.repository.api.collectAsState()
    var hosts by remember(api) { mutableStateOf<List<VpsHostEntry>?>(null) }
    var error by remember(api) { mutableStateOf<String?>(null) }
    var reload by remember { mutableIntStateOf(0) }

    PollingEffect(
        api = api, intervalMs = 60_000,
        onResult = { hosts = it.hosts }, onError = { error = it },
    ) { it.vpsList() }

    LazyColumn(
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        modifier = Modifier.fillMaxSize(),
    ) {
        item(key = "titulo") {
            ScreenHeader("Servidores", "El estado de tus VPS") {
                IconButton(onClick = { reload++ }, enabled = !hosts.isNullOrEmpty()) {
                    Icon(PandaIcons.refresh, contentDescription = "Volver a consultar")
                }
            }
        }
        val list = hosts
        when {
            api == null -> item {
                EmptyState(
                    "Conecta un PC en Sistema, Ajustes para ver sus servidores.",
                    icon = PandaIcons.computer,
                )
            }
            list == null -> {
                error?.let { item { ErrorCard(it) } } ?: items(2) { LoadingCard() }
            }
            list.isEmpty() -> item {
                EmptyState(
                    "No hay servidores configurados. Se agregan en la sección [vps.hosts] " +
                        "de la configuración del servicio del PC.",
                    icon = PandaIcons.cloud,
                )
            }
            else -> items(list, key = { it.alias }) { host ->
                ServerCard(api = api, host = host, reload = reload)
            }
        }
    }
}

@Composable
private fun ServerCard(api: PandaApi?, host: VpsHostEntry, reload: Int) {
    var summary by remember(api, host.alias) { mutableStateOf<VpsSummary?>(null) }
    var loading by remember(api, host.alias) { mutableStateOf(true) }

    LaunchedEffect(api, host.alias, reload) {
        val current = api ?: return@LaunchedEffect
        loading = true
        summary = try {
            withContext(Dispatchers.IO) { current.vpsSummary(host.alias) }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            VpsSummary(alias = host.alias, error = e.message ?: e::class.simpleName)
        }
        loading = false
    }

    val colors = LocalPandaColors.current
    val s = summary
    val failed = s?.error != null
    val name = host.label.ifBlank { host.alias }
    PandaCard(
        title = name.uppercase(),
        accent = if (failed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary,
        highlight = failed,
        trailing = {
            when {
                loading -> StatusPill("Consultando", MaterialTheme.colorScheme.onSurfaceVariant)
                failed -> StatusPill("Sin respuesta", MaterialTheme.colorScheme.error)
                else -> StatusPill("En línea", colors.green)
            }
        },
    ) {
        val info = s?.info
        when {
            s == null -> Text(
                "Entrando por SSH…",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            failed -> {
                val raw = s.error.orEmpty()
                Text(
                    friendlyError(raw)
                        ?: "El PC no pudo entrar a este servidor por SSH. Puede estar apagado o sin red.",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurface,
                )
                Text(
                    raw.take(200),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            info != null -> ServerInfo(info)
            // Servidor con un comando de resumen propio: su salida tal cual.
            else -> Text(
                s.output.ifBlank { "El servidor respondió sin datos." },
                style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                color = MaterialTheme.colorScheme.onSurface,
            )
        }
    }
}

@Composable
private fun ServerInfo(info: VpsInfo) {
    Text(
        listOf(info.hostname, "encendido hace ${fmtDuration(info.uptimeS)}")
            .filter { it.isNotBlank() }.joinToString("  ·  "),
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
    val cores = info.cores.coerceAtLeast(1)
    info.load.firstOrNull()?.let { load ->
        Spacer(Modifier.height(4.dp))
        // La carga cuenta procesos usando o esperando CPU: llena la barra
        // cuando iguala al número de núcleos.
        StatBar(
            "Carga", load, max = cores.toDouble(),
            valueText = fmtNum(load),
            detail = if (cores == 1) "1 núcleo" else "$cores núcleos",
            warnAt = 0.70, critAt = 1.0,
        )
    }
    info.mem?.let { m ->
        Spacer(Modifier.height(8.dp))
        StatBar("Memoria", m.pct, detail = fmtGbOf(m.usedG, m.totalG))
    }
    info.disk?.let { d ->
        Spacer(Modifier.height(8.dp))
        StatBar(
            "Disco", d.pct,
            detail = "${fmtGbOf(d.usedG, d.totalG)} · quedan " +
                "${fmtGb((d.totalG - d.usedG).coerceAtLeast(0.0))} libres",
            warnAt = 0.80, critAt = 0.90,
        )
    }
    if (info.containers.isNotEmpty()) {
        val running = info.containers.count { it.state == "running" }
        val stopped = info.containers.filter { it.state != "running" }
        Spacer(Modifier.height(10.dp))
        KeyValue(
            "Contenedores",
            if (stopped.isEmpty()) "$running en marcha"
            else "$running en marcha · ${stopped.size} detenidos",
            valueColor = if (stopped.isEmpty()) MaterialTheme.colorScheme.onSurface
                         else LocalPandaColors.current.orange,
        )
        if (stopped.isNotEmpty()) {
            Text(
                "Detenidos: " + stopped.take(6).joinToString(", ") { it.name } +
                    if (stopped.size > 6) "…" else "",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}
