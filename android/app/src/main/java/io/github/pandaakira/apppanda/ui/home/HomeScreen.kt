package io.github.pandaakira.apppanda.ui.home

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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.models.DiskMount
import io.github.pandaakira.apppanda.data.models.SseEvent
import io.github.pandaakira.apppanda.data.models.SystemStatus
import io.github.pandaakira.apppanda.ui.components.EmptyState
import io.github.pandaakira.apppanda.ui.components.ErrorCard
import io.github.pandaakira.apppanda.ui.components.Level
import io.github.pandaakira.apppanda.ui.components.LoadingCard
import io.github.pandaakira.apppanda.ui.components.MiniStat
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.PollingEffect
import io.github.pandaakira.apppanda.ui.components.StatBar
import io.github.pandaakira.apppanda.ui.components.StatusPill
import io.github.pandaakira.apppanda.ui.components.UnlockCard
import io.github.pandaakira.apppanda.ui.components.WakeCard
import io.github.pandaakira.apppanda.ui.components.diskName
import io.github.pandaakira.apppanda.ui.components.fmtClock
import io.github.pandaakira.apppanda.ui.components.fmtDuration
import io.github.pandaakira.apppanda.ui.components.fmtGb
import io.github.pandaakira.apppanda.ui.components.fmtGbOf
import io.github.pandaakira.apppanda.ui.components.fmtNum
import io.github.pandaakira.apppanda.ui.components.fmtPct
import io.github.pandaakira.apppanda.ui.components.fmtTemp
import io.github.pandaakira.apppanda.ui.components.levelColor
import io.github.pandaakira.apppanda.ui.components.levelOf
import io.github.pandaakira.apppanda.ui.components.physicalDisks
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import io.github.pandaakira.apppanda.ui.theme.PandaIcons
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** Sin evento ni latido del PC en este lapso, se da por desconectado. */
private const val CONNECTION_WINDOW_MS = 45_000L

/** Lo que requiere atención: discos casi llenos y servicios caídos. */
private data class Attention(
    val fullDisks: List<DiskMount> = emptyList(),
    val failedServices: List<String> = emptyList(),
) {
    val isEmpty: Boolean get() = fullDisks.isEmpty() && failedServices.isEmpty()
}

/**
 * Inicio: de un vistazo, si el PC está conectado y cómo está. Arriba el
 * equipo y su estado; después el uso en vivo; lo que requiere atención solo
 * aparece cuando hay algo; al final, la actividad reciente.
 */
@Composable
fun HomeScreen(app: PandaApp, onGoSetup: () -> Unit) {
    val api by app.repository.api.collectAsState()
    var status by remember(api) { mutableStateOf<SystemStatus?>(null) }
    var error by remember(api) { mutableStateOf<String?>(null) }
    var attention by remember(api) { mutableStateOf(Attention()) }
    val live by app.repository.lastMetrics.collectAsState()
    val events by app.repository.recentEvents.collectAsState()

    PollingEffect(
        api = api, intervalMs = 8_000,
        onResult = { status = it }, onError = { error = it },
    ) { it.systemStatus() }

    // Discos y servicios cambian lento: una consulta por minuto alcanza.
    PollingEffect(
        api = api, intervalMs = 60_000,
        onResult = { attention = it }, onError = {},
    ) { a ->
        Attention(
            fullDisks = runCatching { a.disk().mounts.physicalDisks().filter { it.pct >= 90 } }
                .getOrDefault(emptyList()),
            failedServices = runCatching { a.services().failed }.getOrDefault(emptyList()),
        )
    }

    // Mantiene abierto el canal en vivo mientras Inicio está a la vista; las
    // lecturas quedan en el repositorio (lastMetrics / recentEvents).
    LaunchedEffect(api) {
        app.repository.events.collect { }
    }

    if (api == null) {
        Column(
            modifier = Modifier.fillMaxSize().padding(24.dp),
            verticalArrangement = Arrangement.Center,
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            EmptyState(
                "Todavía no hay ningún PC conectado. Agrega la dirección y el token de tu PC para empezar.",
                icon = PandaIcons.computer,
            )
            Button(onClick = onGoSetup) { Text("Conectar un PC") }
        }
        return
    }

    LazyColumn(
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        modifier = Modifier.fillMaxSize(),
    ) {
        item(key = "encabezado") {
            HomeHeader(app = app, status = status)
            // Solo aparece si el PC está bloqueado o en la pantalla de login.
            UnlockCard(app = app, onlyWhenNeeded = true, modifier = Modifier.padding(top = 12.dp))
        }

        error?.let {
            item(key = "error") { ErrorCard(it) }
            // Sin respuesta del PC: quizás está apagado, ofrecer encenderlo.
            item(key = "encender") { WakeCard(app = app) }
        }

        item(key = "ahora") {
            val s = status
            if (s == null && live == null) {
                if (error == null) LoadingCard(lines = 5)
            } else {
                NowCard(status = s, live = live)
            }
        }

        if (!attention.isEmpty) {
            item(key = "atencion") { AttentionCard(attention) }
        }

        item(key = "actividad") { ActivityCard(events) }
    }
}

/** Uso en vivo: CPU, RAM, GPU y temperaturas. */
@Composable
private fun NowCard(status: SystemStatus?, live: SseEvent?) {
    val cpu = live?.cpuPct ?: status?.cpu?.pct
    val ram = live?.ramPct ?: status?.ram?.pct
    PandaCard(title = "AHORA") {
        cpu?.let {
            StatBar(
                "CPU", it,
                detail = status?.let { s ->
                    "${s.cpu.cores} núcleos · carga ${fmtNum(s.load.m1, 1)}"
                },
            )
        }
        ram?.let {
            Spacer(Modifier.height(8.dp))
            StatBar(
                "RAM", it,
                detail = status?.let { s -> fmtGbOf(s.ram.usedG, s.ram.totalG) },
            )
        }
        live?.gpuPct?.let {
            Spacer(Modifier.height(8.dp))
            StatBar("GPU", it)
        }
        val cpuTemp = live?.cpuTemp
        val gpuTemp = live?.gpuTemp
        if (cpuTemp != null || gpuTemp != null) {
            Spacer(Modifier.height(14.dp))
            Row(Modifier.fillMaxWidth()) {
                cpuTemp?.let { TempStat("Temperatura CPU", it, 80.0, 92.0, Modifier.weight(1f)) }
                gpuTemp?.let { TempStat("Temperatura GPU", it, 80.0, 95.0, Modifier.weight(1f)) }
            }
        }
    }
}

@Composable
private fun TempStat(label: String, c: Double, warnAt: Double, critAt: Double, modifier: Modifier) {
    val level = levelOf(c, warnAt, critAt)
    MiniStat(
        label = label,
        value = fmtTemp(c),
        modifier = modifier,
        color = if (level == Level.Ok) MaterialTheme.colorScheme.onSurface else levelColor(level),
    )
}

@Composable
private fun AttentionCard(a: Attention) {
    val warn = LocalPandaColors.current.orange
    PandaCard(title = "REQUIERE ATENCIÓN", accent = warn, highlight = true) {
        a.fullDisks.forEach { d ->
            AttentionRow(
                "Disco ${diskName(d.mount)} al ${fmtPct(d.pct)}",
                "Quedan ${fmtGb((d.sizeG - d.usedG).coerceAtLeast(0.0))} libres",
            )
        }
        if (a.failedServices.isNotEmpty()) {
            val n = a.failedServices.size
            AttentionRow(
                if (n == 1) "1 servicio caído" else "$n servicios caídos",
                a.failedServices.take(4).joinToString(", ") + if (n > 4) "…" else "",
            )
        }
    }
}

@Composable
private fun AttentionRow(title: String, detail: String) {
    Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.Top) {
        Icon(
            PandaIcons.warning,
            contentDescription = null,
            tint = LocalPandaColors.current.orange,
            modifier = Modifier.padding(top = 1.dp).size(18.dp),
        )
        Spacer(Modifier.width(10.dp))
        Column {
            Text(
                title,
                style = MaterialTheme.typography.titleSmall,
                color = MaterialTheme.colorScheme.onSurface,
            )
            Text(
                detail,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun ActivityCard(events: List<SseEvent>) {
    PandaCard(title = "ACTIVIDAD", accent = MaterialTheme.colorScheme.onSurfaceVariant) {
        if (events.isEmpty()) {
            Text(
                "Sin novedades. Aquí aparecen los arranques, las sesiones nuevas, " +
                    "los servicios caídos y las alertas del PC.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        } else {
            events.take(6).forEach { evt ->
                val (title, detail) = describeEvent(evt)
                Row(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                    Text(
                        fmtClock(evt.ts),
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.width(48.dp).padding(top = 2.dp),
                    )
                    Column(Modifier.weight(1f)) {
                        Text(
                            title,
                            style = MaterialTheme.typography.bodyMedium,
                            color = if (evt.type == "service_failed" || evt.type == "alert")
                                LocalPandaColors.current.orange
                            else MaterialTheme.colorScheme.onSurface,
                        )
                        if (detail.isNotBlank()) {
                            Text(
                                detail,
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }
        }
    }
}

/** Evento del PC en palabras: (qué pasó, detalle). */
private fun describeEvent(evt: SseEvent): Pair<String, String> = when (evt.type) {
    "service_failed" -> "Servicio caído" to evt.unit.orEmpty()
    "session_new" -> "Sesión nueva" to evt.session.orEmpty()
    "boot" -> "El PC arrancó" to evt.hostname.orEmpty()
    "resume" -> "Volvió de la suspensión" to
        (evt.gapS?.let { "Estuvo suspendido ${fmtDuration(it)}" } ?: "")
    "alert" -> (evt.title?.takeIf { it.isNotBlank() } ?: "Alerta") to
        listOfNotNull(evt.key, evt.valueStr ?: evt.value?.let { fmtNum(it, 1) }).joinToString(": ")
    else -> evt.type.replace('_', ' ').replaceFirstChar { it.uppercase() } to ""
}

/**
 * Encabezado: nombre del equipo (con selector si hay más de un PC), estado de
 * la conexión y hace cuánto está encendido.
 */
@Composable
private fun HomeHeader(app: PandaApp, status: SystemStatus?) {
    val profiles by app.settings.profiles.collectAsState(initial = emptyList())
    val activeId by app.settings.activeProfileId.collectAsState(initial = "")
    val scope = rememberCoroutineScope()
    var expanded by remember { mutableStateOf(false) }

    val connected = rememberConnected(app)
    val name = profiles.firstOrNull { it.id == activeId }?.name?.takeIf { it.isNotBlank() }
        ?: status?.hostname ?: "Mi PC"
    val canSwitch = profiles.size > 1

    Column(Modifier.fillMaxWidth()) {
        Box {
            Row(
                modifier = Modifier
                    .then(
                        if (canSwitch) Modifier.clickable(
                            onClickLabel = "Cambiar de PC",
                            role = Role.DropdownList,
                        ) { expanded = true } else Modifier,
                    )
                    .heightIn(min = 48.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    name,
                    style = MaterialTheme.typography.headlineLarge,
                    color = MaterialTheme.colorScheme.primary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (canSwitch) {
                    Spacer(Modifier.width(4.dp))
                    Icon(
                        PandaIcons.expandMore,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.primary,
                    )
                }
            }
            DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
                profiles.forEach { p ->
                    val active = p.id == activeId
                    DropdownMenuItem(
                        text = { Text(p.name.ifBlank { "PC" }) },
                        leadingIcon = {
                            if (active) {
                                Icon(
                                    PandaIcons.check,
                                    contentDescription = "Activo",
                                    tint = LocalPandaColors.current.green,
                                )
                            } else {
                                Spacer(Modifier.size(24.dp))
                            }
                        },
                        onClick = {
                            expanded = false
                            if (!active) scope.launch { app.settings.setActiveProfile(p.id) }
                        },
                    )
                }
            }
        }
        StatusPill(
            if (connected) "Conectado" else "Sin conexión",
            if (connected) LocalPandaColors.current.green else LocalPandaColors.current.red,
        )
        status?.let {
            Spacer(Modifier.height(2.dp))
            Text(
                // Si el perfil ya se llama como el equipo, no se repite.
                listOfNotNull(
                    it.hostname.takeIf { h -> !h.equals(name, ignoreCase = true) },
                    "Encendido hace ${fmtDuration(it.uptimeS)}",
                ).joinToString("  ·  "),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

/**
 * `true` mientras haya llegado un evento o un latido del PC en los últimos
 * 45 s. En vez de revisar el reloj cada segundo, duerme hasta el momento en
 * que la conexión se daría por perdida: solo recompone cuando el estado cambia.
 */
@Composable
private fun rememberConnected(app: PandaApp): Boolean {
    val lastEventAt by app.repository.lastEventAt.collectAsState()
    // El latido del canal (cada ~25 s) también cuenta: el agente liviano del
    // Enlace no manda métricas periódicas.
    val lastByteAt by app.repository.lastByteAt.collectAsState()
    val last = maxOf(lastEventAt, lastByteAt)
    val connected by produceState(
        initialValue = last > 0 && System.currentTimeMillis() - last < CONNECTION_WINDOW_MS,
        last,
    ) {
        val age = System.currentTimeMillis() - last
        value = last > 0 && age < CONNECTION_WINDOW_MS
        if (value) {
            delay(CONNECTION_WINDOW_MS - age)
            value = false
        }
    }
    return connected
}
