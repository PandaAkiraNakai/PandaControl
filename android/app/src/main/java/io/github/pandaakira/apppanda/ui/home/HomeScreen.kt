package io.github.pandaakira.apppanda.ui.home
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors

import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.ui.Alignment
import kotlinx.coroutines.delay
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.PandaApi
import io.github.pandaakira.apppanda.data.models.SseEvent
import io.github.pandaakira.apppanda.data.models.SystemStatus
import io.github.pandaakira.apppanda.ui.components.EmptyState
import io.github.pandaakira.apppanda.ui.components.KeyValue
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.StatBar
import io.github.pandaakira.apppanda.ui.components.UnlockCard
import io.github.pandaakira.apppanda.ui.components.WakeCard
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
fun HomeScreen(app: PandaApp, onGoSetup: () -> Unit) {
    val api by app.repository.api.collectAsState()
    var status by remember { mutableStateOf<SystemStatus?>(null) }
    var liveCpu by remember { mutableStateOf<Double?>(null) }
    var liveRam by remember { mutableStateOf<Double?>(null) }
    var liveGpu by remember { mutableStateOf<Double?>(null) }
    var liveCpuTemp by remember { mutableStateOf<Double?>(null) }
    var liveGpuTemp by remember { mutableStateOf<Double?>(null) }
    val events = remember { mutableStateListOf<SseEvent>() }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    io.github.pandaakira.apppanda.ui.components.PollingEffect(
        api = api, intervalMs = 8_000,
        onResult = { status = it }, onError = { error = it?.take(140) },
    ) { it.systemStatus() }

    LaunchedEffect(api) {
        app.repository.events.collect { evt ->
            when (evt.type) {
                "metric_tick" -> {
                    evt.cpuPct?.let { liveCpu = it }
                    evt.ramPct?.let { liveRam = it }
                    evt.gpuPct?.let { liveGpu = it }
                    evt.cpuTemp?.let { liveCpuTemp = it }
                    evt.gpuTemp?.let { liveGpuTemp = it }
                }
                else -> {
                    events.add(0, evt)
                    if (events.size > 30) events.removeAt(events.lastIndex)
                }
            }
        }
    }

    if (api == null) {
        Column(
            modifier = Modifier.fillMaxSize().padding(24.dp),
            verticalArrangement = Arrangement.Center,
            horizontalAlignment = androidx.compose.ui.Alignment.CenterHorizontally,
        ) {
            Text(
                "Sin backend configurado",
                style = MaterialTheme.typography.headlineMedium,
                color = MaterialTheme.colorScheme.primary,
            )
            Spacer(Modifier.height(16.dp))
            Button(onClick = onGoSetup) { Text("Configurar ahora") }
        }
        return
    }

    LazyColumn(
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        modifier = Modifier.fillMaxSize(),
    ) {
        item {
            ProfileQuickSwitch(app = app)
            HomeHeader(app = app, hostname = status?.hostname)
            status?.let {
                Text(
                    "${it.kernel}  ·  uptime ${fmtUptime(it.uptimeS)}",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            // Solo aparece si el PC está bloqueado o en la pantalla de login.
            UnlockCard(app = app, onlyWhenNeeded = true, modifier = Modifier.padding(top = 12.dp))
        }

        error?.let {
            item {
                PandaCard(title = "ERROR", accent = MaterialTheme.colorScheme.error) {
                    Text(it, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.error)
                }
            }
            // Sin respuesta del PC: quizás está apagado, ofrecer encenderlo.
            item { WakeCard(app = app) }
        }

        item {
            PandaCard(title = "LIVE :: CPU + RAM", accent = LocalPandaColors.current.yellow) {
                StatBar("CPU", liveCpu ?: status?.cpu?.pct ?: 0.0)
                StatBar("RAM", liveRam ?: status?.ram?.pct ?: 0.0)
                status?.let {
                    Spacer(Modifier.height(4.dp))
                    KeyValue("Cores", it.cpu.cores.toString())
                    KeyValue("Load 1m", "%.2f".format(it.load.m1))
                    KeyValue("RAM total", "%.1f GB".format(it.ram.totalG))
                }
            }
        }

        item {
            PandaCard(title = "LIVE :: GPU + TEMPS", accent = LocalPandaColors.current.magenta) {
                StatBar("GPU", liveGpu ?: 0.0)
                Spacer(Modifier.height(4.dp))
                KeyValue("Temp CPU", liveCpuTemp?.let { "%.1f °C".format(it) } ?: "—")
                KeyValue("Temp GPU", liveGpuTemp?.let { "%.1f °C".format(it) } ?: "—")
            }
        }

        item {
            PandaCard(title = "EVENTS :: ${events.size}", accent = LocalPandaColors.current.cyan) {
                if (events.isEmpty()) {
                    EmptyState("Esperando eventos del backend (alerts, boot, services failed…)")
                } else {
                    events.take(8).forEach { evt ->
                        Text(
                            "${evt.type.padEnd(16)} ${formatEvent(evt)}",
                            style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                            color = MaterialTheme.colorScheme.onSurface,
                            modifier = Modifier.padding(vertical = 2.dp).fillMaxWidth(),
                        )
                    }
                }
            }
        }
    }
}

private fun fmtUptime(secs: Double): String {
    val s = secs.toLong()
    val d = s / 86400
    val h = (s % 86400) / 3600
    val m = (s % 3600) / 60
    return if (d > 0) "${d}d ${h}h ${m}m" else "${h}h ${m}m"
}

/** Switch rápido de PC en el encabezado del Home. Solo aparece cuando hay 2+
 *  perfiles; tocar la chip despliega la lista y elegir otro reconecta la app
 *  al backend de ese perfil (cambia `settings.config`). */
@Composable
private fun ProfileQuickSwitch(app: PandaApp) {
    val profiles by app.settings.profiles.collectAsState(initial = emptyList())
    val activeId by app.settings.activeProfileId.collectAsState(initial = "")
    val scope = rememberCoroutineScope()
    var expanded by remember { mutableStateOf(false) }

    if (profiles.size < 2) return

    val activeName = profiles.firstOrNull { it.id == activeId }?.name?.ifBlank { "PC" } ?: "PC"
    Box {
        Text(
            "⌄ $activeName",
            style = MaterialTheme.typography.labelLarge,
            color = LocalPandaColors.current.cyan,
            modifier = Modifier
                .clickable { expanded = true }
                .padding(horizontal = 6.dp, vertical = 2.dp),
        )
        DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
            profiles.forEach { p ->
                DropdownMenuItem(
                    text = {
                        Text(
                            if (p.id == activeId) "● ${p.name}" else p.name,
                            color = if (p.id == activeId) LocalPandaColors.current.green
                            else MaterialTheme.colorScheme.onSurface,
                        )
                    },
                    onClick = {
                        expanded = false
                        scope.launch { app.settings.setActiveProfile(p.id) }
                    },
                )
            }
        }
    }
}

@Composable
private fun HomeHeader(app: PandaApp, hostname: String?) {
    val lastEventAt by app.repository.lastEventAt.collectAsState()
    // El latido del SSE (": heartbeat" cada ~25 s) también cuenta: el agente
    // liviano del Enlace no manda métricas periódicas.
    val lastByteAt by app.repository.lastByteAt.collectAsState()
    var nowMs by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) {
        while (true) {
            nowMs = System.currentTimeMillis()
            delay(1_000)
        }
    }
    val ultimo = maxOf(lastEventAt, lastByteAt)
    val connected = ultimo > 0 && (nowMs - ultimo) < 45_000
    val okColor = LocalPandaColors.current.green
    val errColor = LocalPandaColors.current.red
    Row(verticalAlignment = Alignment.CenterVertically) {
        Canvas(modifier = Modifier.size(10.dp)) {
            drawCircle(if (connected) okColor else errColor)
        }
        Spacer(Modifier.width(8.dp))
        Text(
            ">> PANDA // ${hostname ?: "—"}",
            style = MaterialTheme.typography.headlineMedium,
            color = MaterialTheme.colorScheme.primary,
        )
        Spacer(Modifier.width(8.dp))
        Text(
            if (connected) "conectado" else "sin conexión",
            style = MaterialTheme.typography.labelSmall,
            color = if (connected) okColor else errColor,
        )
    }
}

private fun formatEvent(evt: SseEvent): String = when (evt.type) {
    "service_failed" -> evt.unit.orEmpty()
    "session_new" -> evt.session.orEmpty()
    "boot" -> "${evt.hostname ?: "?"} (${evt.bootId?.take(8)})"
    "resume" -> "gap ≈ ${evt.gapS?.toInt() ?: "?"} s"
    "alert" -> "${evt.key ?: "?"} = ${evt.valueStr ?: evt.value}"
    else -> ""
}
