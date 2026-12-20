package io.github.pandaakira.apppanda.ui.status

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ScrollableTabRow
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.models.NetInterface
import io.github.pandaakira.apppanda.ui.components.EmptyState
import io.github.pandaakira.apppanda.ui.components.KeyValue
import io.github.pandaakira.apppanda.ui.components.Level
import io.github.pandaakira.apppanda.ui.components.MiniStat
import io.github.pandaakira.apppanda.ui.components.NetKind
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.PolledList
import io.github.pandaakira.apppanda.ui.components.StatBar
import io.github.pandaakira.apppanda.ui.components.diskName
import io.github.pandaakira.apppanda.ui.components.fmtBytes
import io.github.pandaakira.apppanda.ui.components.fmtDuration
import io.github.pandaakira.apppanda.ui.components.fmtGb
import io.github.pandaakira.apppanda.ui.components.fmtGbOf
import io.github.pandaakira.apppanda.ui.components.fmtNum
import io.github.pandaakira.apppanda.ui.components.fmtRate
import io.github.pandaakira.apppanda.ui.components.fmtTemp
import io.github.pandaakira.apppanda.ui.components.grouped
import io.github.pandaakira.apppanda.ui.components.levelColor
import io.github.pandaakira.apppanda.ui.components.levelOf
import io.github.pandaakira.apppanda.ui.components.netKind
import io.github.pandaakira.apppanda.ui.components.netLabel
import io.github.pandaakira.apppanda.ui.components.physicalDisks
import io.github.pandaakira.apppanda.ui.more.LogsScreen
import io.github.pandaakira.apppanda.ui.more.ProcessesScreen
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import io.github.pandaakira.apppanda.ui.theme.PandaIcons
import io.github.pandaakira.apppanda.ui.trends.TrendsScreen

/** Cuántas redes virtuales se listan antes de resumir el resto. */
private const val VIRTUAL_SHOWN = 5

private val tabs = listOf(
    "Resumen", "Discos", "Red", "Temperatura", "GPU", "Procesos", "Registros", "Histórico",
)

@Composable
fun MonitorScreen(app: PandaApp) {
    val api by app.repository.api.collectAsState()
    // Guardada: al volver de otra pestaña sigue en la misma sección.
    var tab by rememberSaveable { mutableIntStateOf(0) }

    if (api == null) {
        EmptyState(
            "Conecta un PC en Sistema, Ajustes para ver su estado.",
            icon = PandaIcons.computer,
        )
        return
    }

    Column(Modifier.fillMaxSize()) {
        ScrollableTabRow(
            selectedTabIndex = tab,
            containerColor = Color.Transparent,
            contentColor = MaterialTheme.colorScheme.primary,
            edgePadding = 8.dp,
        ) {
            tabs.forEachIndexed { i, label ->
                Tab(
                    selected = tab == i,
                    onClick = { tab = i },
                    selectedContentColor = MaterialTheme.colorScheme.primary,
                    unselectedContentColor = MaterialTheme.colorScheme.onSurfaceVariant,
                    text = { Text(label, style = MaterialTheme.typography.labelLarge, maxLines = 1) },
                )
            }
        }

        when (tab) {
            0 -> SystemTab(app)
            1 -> DiskTab(app)
            2 -> NetTab(app)
            3 -> TempsTab(app)
            4 -> GpuTab(app)
            5 -> ProcessesScreen(app)
            6 -> LogsScreen(app)
            7 -> TrendsScreen(app)
        }
    }
}

@Composable
private fun SystemTab(app: PandaApp) = PolledList(
    app = app, intervalMs = 8_000, skeletons = 3,
    fetch = { it.systemStatus() },
) { d ->
    item(key = "equipo") {
        PandaCard(title = "EQUIPO") {
            KeyValue("Nombre", d.hostname)
            KeyValue("Sistema", "Linux ${d.kernel}")
            KeyValue("Encendido hace", fmtDuration(d.uptimeS))
        }
    }
    item(key = "cpu") {
        PandaCard(title = "PROCESADOR") {
            StatBar("Uso de CPU", d.cpu.pct)
            Spacer(Modifier.height(10.dp))
            KeyValue("Núcleos", d.cpu.cores.toString())
        }
    }
    item(key = "carga") {
        // La carga cuenta los procesos que usan o esperan CPU: por encima del
        // número de núcleos, el equipo está saturado.
        val cores = d.cpu.cores.coerceAtLeast(1)
        @Composable
        fun load(label: String, v: Double, modifier: Modifier) {
            val level = levelOf(v / cores, 1.0, 1.5)
            MiniStat(
                label, fmtNum(v), modifier,
                color = if (level == Level.Ok) MaterialTheme.colorScheme.onSurface
                        else levelColor(level),
            )
        }
        PandaCard(title = "CARGA DEL SISTEMA") {
            Row(Modifier.fillMaxWidth()) {
                load("Último minuto", d.load.m1, Modifier.weight(1f))
                load("5 min", d.load.m5, Modifier.weight(1f))
                load("15 min", d.load.m15, Modifier.weight(1f))
            }
            Spacer(Modifier.height(8.dp))
            Text(
                "Procesos usando o esperando el procesador. Con $cores núcleos, " +
                    "por encima de $cores el equipo está saturado.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
    item(key = "ram") {
        PandaCard(title = "MEMORIA") {
            StatBar("Uso de RAM", d.ram.pct, detail = fmtGbOf(d.ram.usedG, d.ram.totalG))
            Spacer(Modifier.height(10.dp))
            KeyValue("Libre", fmtGb((d.ram.totalG - d.ram.usedG).coerceAtLeast(0.0)))
        }
    }
}

@Composable
private fun DiskTab(app: PandaApp) = PolledList(
    app = app, intervalMs = 30_000, skeletons = 3,
    fetch = { it.disk() },
) { data ->
    val disks = data.mounts.physicalDisks()
    if (disks.isEmpty()) {
        item { EmptyState("El PC no informó ningún disco.", icon = PandaIcons.storage) }
    }
    items(disks.size, key = { disks[it].source + disks[it].mount }) { i ->
        val m = disks[i]
        PandaCard(title = diskName(m.mount).uppercase()) {
            StatBar(
                "Ocupado", m.pct,
                detail = "${fmtGbOf(m.usedG, m.sizeG)} · quedan " +
                    "${fmtGb((m.sizeG - m.usedG).coerceAtLeast(0.0))} libres",
                warnAt = 0.80, critAt = 0.90,
            )
            Spacer(Modifier.height(8.dp))
            Text(
                "${m.source}  ·  ${m.mount}",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun NetTab(app: PandaApp) = PolledList(
    app = app, intervalMs = 5_000, skeletons = 2,
    fetch = { it.net() },
) { d ->
    val all = d.interfaces.toList()
    val used = all.filter { (_, i) -> i.rxTotal > 0 || i.txTotal > 0 }
    val main = used.filter { (name, _) -> netKind(name) != NetKind.Virtual }
        .sortedByDescending { (_, i) -> i.rxBps + i.txBps }
    val virtual = used.filter { (name, _) -> netKind(name) == NetKind.Virtual }
        .sortedByDescending { (_, i) -> i.rxBps + i.txBps }
    val idle = all.filter { (_, i) -> i.rxTotal == 0L && i.txTotal == 0L }.map { it.first }

    if (all.isEmpty()) {
        item { EmptyState("El PC no informó interfaces de red.", icon = PandaIcons.lan) }
    }
    items(main.size, key = { "if-" + main[it].first }) { i ->
        val (name, info) = main[i]
        InterfaceCard(name, info)
    }
    if (d.pings.isNotEmpty()) {
        item(key = "latencia") {
            PandaCard(title = "LATENCIA") {
                d.pings.forEach { p ->
                    val ms = p.rttMs ?: 0.0
                    KeyValue(
                        p.host,
                        if (p.ok) "${fmtNum(ms, if (ms < 10) 1 else 0)} ms" else "sin respuesta",
                        valueColor = when {
                            !p.ok -> LocalPandaColors.current.red
                            ms >= 150 -> LocalPandaColors.current.orange
                            else -> MaterialTheme.colorScheme.onSurface
                        },
                    )
                }
            }
        }
    }
    if (virtual.isNotEmpty()) {
        item(key = "virtuales") {
            PandaCard(
                title = "REDES VIRTUALES",
                accent = MaterialTheme.colorScheme.onSurfaceVariant,
            ) {
                Text(
                    "Puentes de Docker y de máquinas virtuales, con su tráfico actual.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Spacer(Modifier.height(4.dp))
                // Las más activas; el resto se resume para no llenar la pantalla.
                virtual.take(VIRTUAL_SHOWN).forEach { (name, info) ->
                    KeyValue(name, "${fmtRate(info.rxBps + info.txBps)}")
                }
                if (virtual.size > VIRTUAL_SHOWN) {
                    Text(
                        "y ${virtual.size - VIRTUAL_SHOWN} más con poco o ningún tráfico",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(top = 4.dp),
                    )
                }
            }
        }
    }
    if (idle.isNotEmpty()) {
        item(key = "sin-uso") {
            Text(
                "Sin uso desde el arranque: ${idle.joinToString(", ")}",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(horizontal = 4.dp),
            )
        }
    }
}

@Composable
private fun InterfaceCard(name: String, info: NetInterface) {
    val icon: ImageVector = when (netKind(name)) {
        NetKind.Wifi -> PandaIcons.wifi
        NetKind.Vpn -> PandaIcons.vpnLock
        NetKind.Wired -> PandaIcons.cable
        else -> PandaIcons.lan
    }
    PandaCard(
        title = "${netLabel(name)} · $name".uppercase(),
        trailing = {
            Icon(
                icon, contentDescription = null,
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(18.dp),
            )
        },
    ) {
        Row(Modifier.fillMaxWidth().padding(top = 4.dp)) {
            RateStat("Bajada", PandaIcons.arrowDownward, info.rxBps, info.rxTotal, Modifier.weight(1f))
            RateStat("Subida", PandaIcons.arrowUpward, info.txBps, info.txTotal, Modifier.weight(1f))
        }
    }
}

@Composable
private fun RateStat(label: String, icon: ImageVector, bps: Double, total: Long, modifier: Modifier) {
    Column(modifier) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(
                icon, contentDescription = null,
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(14.dp),
            )
            Spacer(Modifier.width(4.dp))
            Text(
                label,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Text(
            fmtRate(bps),
            style = MaterialTheme.typography.titleLarge,
            color = MaterialTheme.colorScheme.onSurface,
        )
        Text(
            "${fmtBytes(total.toDouble())} en total",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun TempsTab(app: PandaApp) = PolledList(
    app = app, intervalMs = 10_000, skeletons = 3,
    fetch = { it.temps() },
) { data ->
    val groups = data.temps.grouped()
    if (groups.isEmpty()) {
        item { EmptyState("El PC no informó sensores de temperatura.", icon = PandaIcons.thermostat) }
    }
    items(groups.size, key = { groups[it].title + groups[it].chips }) { i ->
        val g = groups[i]
        PandaCard(title = g.title.uppercase()) {
            g.rows.forEach { (label, c) ->
                val level = levelOf(c, g.warnAt, g.critAt)
                KeyValue(
                    label, fmtTemp(c),
                    valueColor = if (level == Level.Ok) MaterialTheme.colorScheme.onSurface
                                 else levelColor(level),
                )
            }
            Spacer(Modifier.height(4.dp))
            Text(
                g.chips,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun GpuTab(app: PandaApp) = PolledList(
    app = app, intervalMs = 10_000, skeletons = 2,
    fetch = { it.gpu() },
) { data ->
    // La de más memoria primero: suele ser la dedicada.
    val gpus = data.gpus.sortedByDescending { it.memTotalG ?: 0.0 }
    if (gpus.isEmpty()) {
        item { EmptyState("El PC no informó ninguna tarjeta gráfica.", icon = PandaIcons.developerBoard) }
    }
    items(gpus.size, key = { gpus[it].name }) { i ->
        val g = gpus[i]
        PandaCard(title = "${g.vendor} · ${g.name}".uppercase()) {
            StatBar("Uso", g.pct ?: 0.0)
            g.memPct?.let { pct ->
                Spacer(Modifier.height(8.dp))
                StatBar(
                    "Memoria de video", pct,
                    detail = g.memTotalG?.let { fmtGbOf(g.memUsedG ?: 0.0, it) },
                )
            }
            if (g.tempC != null || g.powerW != null || g.fanRpm != null) {
                Spacer(Modifier.height(14.dp))
                Row(Modifier.fillMaxWidth()) {
                    g.tempC?.let {
                        val level = levelOf(it, 80.0, 95.0)
                        MiniStat(
                            "Temperatura", fmtTemp(it), Modifier.weight(1f),
                            color = if (level == Level.Ok) MaterialTheme.colorScheme.onSurface
                                    else levelColor(level),
                        )
                    }
                    g.powerW?.let { MiniStat("Consumo", "${fmtNum(it, 0)} W", Modifier.weight(1f)) }
                    g.fanRpm?.let {
                        MiniStat(
                            "Ventilador",
                            if (it == 0) "Detenido" else "$it rpm",
                            Modifier.weight(1f),
                        )
                    }
                }
            }
        }
    }
}
