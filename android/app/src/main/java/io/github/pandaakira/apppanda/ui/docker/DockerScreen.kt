package io.github.pandaakira.apppanda.ui.docker

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.models.DockerContainer
import io.github.pandaakira.apppanda.data.models.DockerResponse
import io.github.pandaakira.apppanda.ui.components.ActionResultBanner
import io.github.pandaakira.apppanda.ui.components.ConfirmDialog
import io.github.pandaakira.apppanda.ui.components.EmptyState
import io.github.pandaakira.apppanda.ui.components.ErrorCard
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.ScreenHeader
import io.github.pandaakira.apppanda.ui.components.pandaDeco
import io.github.pandaakira.apppanda.ui.components.rememberActionExecutor
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
private fun stateColor(state: String): Color = when (state) {
    "running" -> LocalPandaColors.current.green
    "paused" -> LocalPandaColors.current.yellow
    "restarting" -> LocalPandaColors.current.orange
    "exited", "dead" -> MaterialTheme.colorScheme.error
    else -> MaterialTheme.colorScheme.onSurfaceVariant
}

private fun dockerActionLabel(act: String): String = when (act) {
    "start" -> "Iniciar"
    "stop" -> "Detener"
    "restart" -> "Reiniciar"
    else -> act
}

/** Traduce el estado que escribe Docker ("Up 8 hours (healthy)"). */
private fun dockerStatusEs(status: String): String {
    var s = status
    listOf(
        "Up About an hour" to "En marcha hace cerca de una hora",
        "Up About a minute" to "En marcha hace cerca de un minuto",
        "Up Less than a second" to "Recién iniciado",
        "Up " to "En marcha hace ",
        "Exited " to "Se detuvo ",
        "Restarting " to "Reiniciando ",
        "Created" to "Creado, sin iniciar",
        " ago" to "",
        "(healthy)" to "· sano",
        "(unhealthy)" to "· con problemas",
        "(health: starting)" to "· comprobando",
        "(Paused)" to "· en pausa",
        " seconds" to " s", " second" to " s",
        " minutes" to " min", " minute" to " min",
        " hours" to " h", " hour" to " h",
        " days" to " días", " day" to " día",
        " weeks" to " semanas", " week" to " semana",
        " months" to " meses", " month" to " mes",
    ).forEach { (en, es) -> s = s.replace(en, es) }
    // "Se detuvo (0) 3 días" → "Se detuvo hace 3 días (código 0)"
    Regex("""^Se detuvo \((\d+)\) (.+)$""").matchEntire(s)?.let { m ->
        s = "Se detuvo hace ${m.groupValues[2]} (código ${m.groupValues[1]})"
    }
    return s
}

private fun dockerStateLabel(state: String): String = when (state) {
    "running" -> "En marcha"
    "paused" -> "En pausa"
    "restarting" -> "Reiniciando"
    "exited" -> "Detenido"
    "dead" -> "Caído"
    "created" -> "Creado"
    else -> state
}

@Composable
fun DockerScreen(app: PandaApp) {
    val api by app.repository.api.collectAsState()
    var data by remember { mutableStateOf<DockerResponse?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var refresh by remember { mutableStateOf(0) }
    var pending by remember { mutableStateOf<Pair<String, String>?>(null) } // (name, action)
    val scope = rememberCoroutineScope()
    val exec = rememberActionExecutor { api }

    LaunchedEffect(api, refresh) {
        val current = api ?: return@LaunchedEffect
        try {
            data = withContext(Dispatchers.IO) { current.dockerList() }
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
        item {
            ScreenHeader(
                "Docker",
                data?.let { d ->
                    val up = d.containers.count { it.state == "running" }
                    "$up de ${d.total} contenedores en marcha"
                } ?: "Contenedores del PC",
            )
        }

        error?.let { item { ErrorCard(it) } }
        data?.error?.let { item { ErrorCard(it) } }
        data?.takeIf { !it.enabled }?.let {
            item { EmptyState("Docker está desactivado en la configuración del servicio del PC.") }
        }

        if (data?.enabled == true && data?.containers?.isEmpty() == true) {
            item { EmptyState("No hay contenedores creados.", icon = io.github.pandaakira.apppanda.ui.theme.PandaIcons.inventory2) }
        }

        items(data?.containers ?: emptyList(), key = { it.id + it.name }) { c ->
            ContainerCard(
                c = c,
                api = api,
                busy = exec.busy,
                onAction = { act -> pending = c.name to act },
            )
        }

        item { ActionResultBanner(exec) }
    }

    pending?.let { (name, act) ->
        ConfirmDialog(
            title = "¿${dockerActionLabel(act)} $name?",
            message = "Se ejecutará docker $act $name en el PC.",
            confirmLabel = dockerActionLabel(act),
            onConfirm = {
                exec.run("${dockerActionLabel(act)} $name") { it.dockerAction(name, act) }
                scope.launch { kotlinx.coroutines.delay(800); refresh++ }
                pending = null
            },
            onDismiss = { pending = null },
        )
    }
}

@Composable
private fun ContainerCard(
    c: DockerContainer,
    api: io.github.pandaakira.apppanda.data.PandaApi?,
    busy: Boolean,
    onAction: (String) -> Unit,
) {
    var expanded by remember { mutableStateOf(false) }
    var logs by remember { mutableStateOf<List<String>?>(null) }
    var logsError by remember { mutableStateOf<String?>(null) }
    val accent = stateColor(c.state)
    val running = c.state == "running"

    LaunchedEffect(expanded, api) {
        if (expanded && logs == null && api != null) {
            try {
                logs = withContext(Dispatchers.IO) { api.dockerLogs(c.name, 200).lines }
                logsError = null
            } catch (e: Exception) {
                logsError = e.message ?: e::class.simpleName
            }
        }
    }

    PandaCard(title = c.image, accent = MaterialTheme.colorScheme.onSurfaceVariant) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(
                Modifier
                    .size(10.dp)
                    .clip(CircleShape)
                    .background(accent),
            )
            Spacer(Modifier.width(8.dp))
            Text(
                c.name,
                style = MaterialTheme.typography.titleMedium,
                color = MaterialTheme.colorScheme.onSurface,
                modifier = Modifier.weight(1f),
            )
            Text(
                dockerStateLabel(c.state),
                style = MaterialTheme.typography.labelMedium,
                color = accent,
            )
        }

        Spacer(Modifier.height(2.dp))
        Text(
            dockerStatusEs(c.status),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        if (c.ports.isNotBlank()) {
            Text(
                c.ports,
                style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }

        Row(
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            modifier = Modifier.padding(top = 8.dp),
        ) {
            if (running) {
                OutlinedButton(
                    onClick = { onAction("restart") }, enabled = !busy,
                    modifier = Modifier.weight(1f),
                    contentPadding = PaddingValues(horizontal = 6.dp),
                ) { Text("Reiniciar", maxLines = 1) }
                OutlinedButton(
                    onClick = { onAction("stop") }, enabled = !busy,
                    modifier = Modifier.weight(1f),
                    contentPadding = PaddingValues(horizontal = 6.dp),
                ) { Text("Detener", maxLines = 1) }
            } else {
                OutlinedButton(
                    onClick = { onAction("start") }, enabled = !busy,
                    modifier = Modifier.weight(1f),
                    contentPadding = PaddingValues(horizontal = 6.dp),
                ) { Text("Iniciar", maxLines = 1) }
            }
            OutlinedButton(
                onClick = { expanded = !expanded },
                modifier = Modifier.weight(1f),
                contentPadding = PaddingValues(horizontal = 6.dp),
            ) { Text(if (expanded) "Ocultar" else "Registro", maxLines = 1) }
        }

        AnimatedVisibility(visible = expanded) {
            Column(Modifier.padding(top = 8.dp)) {
                logsError?.let { ErrorCard(it) }
                val lines = logs
                when {
                    lines == null && logsError == null ->
                        Text("Cargando el registro…", style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant)
                    lines != null && lines.isEmpty() ->
                        Text("El contenedor no ha escrito nada.", style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant)
                    lines != null -> Box(
                        Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(8.dp))
                            .background(MaterialTheme.colorScheme.surfaceVariant)
                            .horizontalScroll(rememberScrollState())
                            .padding(8.dp),
                    ) {
                        Text(
                            lines.takeLast(200).joinToString("\n"),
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
