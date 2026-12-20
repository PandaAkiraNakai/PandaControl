package io.github.pandaakira.apppanda.ui.more

import androidx.compose.material3.Icon
import io.github.pandaakira.apppanda.ui.components.pandaSurface
import io.github.pandaakira.apppanda.ui.theme.PandaIcons
import androidx.compose.foundation.layout.size
import io.github.pandaakira.apppanda.ui.theme.LocalPandaShapes
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Slider
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.models.MediaStatus
import io.github.pandaakira.apppanda.ui.components.EmptyState
import io.github.pandaakira.apppanda.ui.components.ErrorCard
import io.github.pandaakira.apppanda.ui.components.KeyValue
import io.github.pandaakira.apppanda.ui.components.pandaDeco
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.ScreenHeader
import kotlinx.coroutines.launch

// ─── Media (MPRIS) ───────────────────────────────────────────────────────────

@Composable
fun MediaScreen(app: PandaApp) {
    val api by app.repository.api.collectAsState()
    var players by remember { mutableStateOf<List<String>>(emptyList()) }
    var statuses by remember { mutableStateOf<Map<String, MediaStatus>>(emptyMap()) }
    var audio by remember {
        mutableStateOf<io.github.pandaakira.apppanda.data.models.AudioResponse?>(null)
    }
    var error by remember { mutableStateOf<String?>(null) }
    var refresh by remember { mutableStateOf(0) }
    var audioRefresh by remember { mutableStateOf(0) }
    val scope = rememberCoroutineScope()
    val exec = io.github.pandaakira.apppanda.ui.components.rememberActionExecutor { api }

    io.github.pandaakira.apppanda.ui.components.PollingEffect(
        api = api, key = refresh, intervalMs = 5_000,
        onResult = { (list, st) -> players = list; statuses = st },
        onError = { error = it },
    ) { current ->
        val list = current.mediaPlayers().players
        val st = list.associateWith {
            runCatching { current.mediaStatus(it) }.getOrNull() ?: MediaStatus()
        }
        list to st
    }

    // Salida de audio: se carga aparte para que un fallo de pactl no tumbe el
    // reproductor (y viceversa). Comparte el mismo ActionExecutor.
    io.github.pandaakira.apppanda.ui.components.PollingEffect(
        api = api, key = audioRefresh, intervalMs = 5_000,
        onResult = { audio = it }, onError = {},
    ) { runCatching { it.audio() }.getOrNull() }

    LazyColumn(
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        modifier = Modifier.fillMaxSize(),
    ) {
        item { ScreenHeader("Reproductor", "Lo que suena en el PC y por dónde sale") }
        when {
            api == null -> item { EmptyState("Conecta un PC en Sistema, Ajustes para controlar su audio.") }
            error != null -> item { ErrorCard(error!!) }
            players.isEmpty() -> item {
                EmptyState(
                    "No hay nada sonando. Abre música o un video en el PC y aparecerá aquí.",
                    icon = PandaIcons.musicNote,
                )
            }
            else -> items(players.size) { i ->
                val p = players[i]
                val s = statuses[p] ?: MediaStatus()
                val playing = s.status == "Playing"
                val accent = when (s.status) {
                    "Playing" -> LocalPandaColors.current.green
                    "Paused" -> LocalPandaColors.current.yellow
                    else -> MaterialTheme.colorScheme.onSurfaceVariant
                }
                val stateLabel = when (s.status) {
                    "Playing" -> "Reproduciendo"
                    "Paused" -> "En pausa"
                    "Stopped" -> "Detenido"
                    else -> s.status
                }
                val run: (String, String) -> Unit = { label, act ->
                    exec.run(label, quiet = true) { it.mediaAction(p, act) }
                    scope.launch { kotlinx.coroutines.delay(400); refresh++ }
                }
                PandaCard(
                    title = p.substringBefore('.').take(28).uppercase(),
                    accent = MaterialTheme.colorScheme.onSurfaceVariant,
                    trailing = {
                        if (stateLabel.isNotBlank()) {
                            io.github.pandaakira.apppanda.ui.components.StatusPill(stateLabel, accent)
                        }
                    },
                ) {
                    if (s.title.isNotBlank()) {
                        Text(
                            s.title,
                            style = MaterialTheme.typography.titleMedium,
                            color = MaterialTheme.colorScheme.onSurface,
                            maxLines = 2,
                            overflow = androidx.compose.ui.text.style.TextOverflow.Ellipsis,
                        )
                    }
                    val by = listOf(s.artist, s.album).filter { it.isNotBlank() }.joinToString(" · ")
                    if (by.isNotBlank()) {
                        Text(
                            by,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 2,
                            overflow = androidx.compose.ui.text.style.TextOverflow.Ellipsis,
                        )
                    }
                    Spacer(Modifier.height(8.dp))
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        IconButton(onClick = { run("Anterior", "previous") }, enabled = !exec.busy) {
                            Icon(PandaIcons.skipPrevious, contentDescription = "Anterior")
                        }
                        androidx.compose.material3.TextButton(
                            onClick = { run("Retroceder 15 s", "seek:-15") }, enabled = !exec.busy,
                        ) { Text("−15 s") }
                        androidx.compose.material3.FilledIconButton(
                            onClick = { run(if (playing) "Pausar" else "Reproducir", "play-pause") },
                            enabled = !exec.busy,
                            modifier = Modifier.size(56.dp),
                        ) {
                            Icon(
                                if (playing) PandaIcons.pause else PandaIcons.playArrow,
                                contentDescription = if (playing) "Pausar" else "Reproducir",
                                modifier = Modifier.size(30.dp),
                            )
                        }
                        androidx.compose.material3.TextButton(
                            onClick = { run("Adelantar 15 s", "seek:+15") }, enabled = !exec.busy,
                        ) { Text("+15 s") }
                        IconButton(onClick = { run("Siguiente", "next") }, enabled = !exec.busy) {
                            Icon(PandaIcons.skipNext, contentDescription = "Siguiente")
                        }
                    }
                    Spacer(Modifier.height(4.dp))
                    androidx.compose.material3.OutlinedButton(
                        onClick = {
                            exec.run("Pantalla completa") { it.mediaAction(p, "fullscreen") }
                        },
                        enabled = !exec.busy,
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Icon(PandaIcons.fullscreen, contentDescription = null, modifier = Modifier.size(18.dp))
                        Spacer(Modifier.width(8.dp))
                        Text("Pantalla completa")
                    }
                }
            }
        }

        // ─── Salida de audio (fusionado con el reproductor) ───
        if (api != null) {
            item {
                io.github.pandaakira.apppanda.ui.components.SectionLabel("SONIDO")
            }

            // Volumen maestro del sink por defecto: slider + mute. El slider
            // usa estado local (sliderVol) para que arrastrar sea fluido y solo
            // manda el POST al soltar (onValueChangeFinished); -1f = "todavía no
            // tocado", así toma el valor real que llega del backend.
            audio?.master?.let { master ->
                item { MasterVolumeCard(master, exec) { audioRefresh++ } }
            }

            // ─── Micrófono ───
            audio?.mic?.takeIf { it.error == null }?.let { mic ->
                item {
                    val accent = MaterialTheme.colorScheme.onSurface
                    val muted = mic.muted == true
                    var micVol by remember(mic.volumePct, mic.muted) {
                        mutableStateOf((mic.volumePct ?: 0).toFloat())
                    }
                    PandaCard(title = "MICRÓFONO") {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            IconButton(onClick = {
                                exec.run(if (muted) "Activar micrófono" else "Silenciar micrófono", quiet = true) {
                                    it.setMicMute("toggle")
                                }
                                scope.launch { kotlinx.coroutines.delay(300); audioRefresh++ }
                            }) {
                                Icon(
                                    if (muted) PandaIcons.micOff else PandaIcons.mic,
                                    contentDescription = if (muted) "Activar micrófono" else "Silenciar micrófono",
                                    tint = if (muted) MaterialTheme.colorScheme.error
                                           else MaterialTheme.colorScheme.onSurface,
                                )
                            }
                            Slider(
                                value = micVol,
                                onValueChange = { micVol = it },
                                onValueChangeFinished = {
                                    exec.run("Micrófono ${micVol.toInt()} %", quiet = true) { it.setMicVolume(micVol.toInt()) }
                                },
                                valueRange = 0f..150f,
                                enabled = !muted && !exec.busy,
                                modifier = Modifier.weight(1f),
                            )
                            Text(if (muted) "Mudo" else "${micVol.toInt()} %",
                                style = MaterialTheme.typography.titleMedium,
                                color = if (muted) MaterialTheme.colorScheme.onSurfaceVariant else accent,
                                modifier = Modifier.width(64.dp), textAlign = TextAlign.End)
                        }
                    }
                }
            }

            // ─── Volumen por aplicación ───
            audio?.apps?.takeIf { it.isNotEmpty() }?.let { apps ->
                item {
                    io.github.pandaakira.apppanda.ui.components.SectionLabel("VOLUMEN POR APLICACIÓN")
                }
                items(apps.size) { i ->
                    val app0 = apps[i]
                    val accent = MaterialTheme.colorScheme.onSurface
                    val muted = app0.muted
                    var v by remember(app0.id, app0.volumePct, app0.muted) {
                        mutableStateOf((app0.volumePct ?: 0).toFloat())
                    }
                    PandaCard(title = app0.label.take(28).uppercase(), accent = MaterialTheme.colorScheme.onSurfaceVariant) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            IconButton(onClick = {
                                exec.run(if (muted) "Activar ${app0.label.take(12)}" else "Silenciar ${app0.label.take(12)}", quiet = true) {
                                    it.setAppMute(app0.id, "toggle")
                                }
                                scope.launch { kotlinx.coroutines.delay(300); audioRefresh++ }
                            }) {
                                Icon(
                                    if (muted) PandaIcons.volumeOff else PandaIcons.volumeUp,
                                    contentDescription = if (muted) "Activar sonido" else "Silenciar",
                                    tint = if (muted) MaterialTheme.colorScheme.error
                                           else MaterialTheme.colorScheme.onSurface,
                                )
                            }
                            Slider(
                                value = v,
                                onValueChange = { v = it },
                                onValueChangeFinished = {
                                    exec.run("${app0.label.take(12)} ${v.toInt()} %", quiet = true) {
                                        it.setAppVolume(app0.id, v.toInt())
                                    }
                                },
                                valueRange = 0f..150f,
                                enabled = !muted && !exec.busy,
                                modifier = Modifier.weight(1f),
                            )
                            Text(if (muted) "Mudo" else "${v.toInt()} %",
                                style = MaterialTheme.typography.titleMedium,
                                color = if (muted) MaterialTheme.colorScheme.onSurfaceVariant else accent,
                                modifier = Modifier.width(64.dp), textAlign = TextAlign.End)
                        }
                    }
                }
            }

            audio?.error?.let { item { ErrorCard(it) } }
            val sinks = audio?.sinks
            item {
                io.github.pandaakira.apppanda.ui.components.SectionLabel("SALIDA DE AUDIO")
                Text(
                    "Toca una salida para que el sonido del PC salga por ahí.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (sinks.isNullOrEmpty()) {
                item { EmptyState("El PC no informó salidas de audio.", icon = PandaIcons.headphones) }
            } else {
                items(sinks.size) { i ->
                    val sink = sinks[i]
                    val isDefault = sink.name == audio?.default
                    Row(
                        Modifier.fillMaxWidth()
                            .pandaSurface(if (isDefault) LocalPandaColors.current.green else null)
                            .clickable(
                                enabled = !isDefault && !exec.busy,
                                onClickLabel = "Usar esta salida",
                            ) {
                                exec.run("Sonido por ${sink.label.take(24)}") {
                                    it.setAudioSink(sink.name)
                                }
                                scope.launch {
                                    kotlinx.coroutines.delay(600)
                                    audioRefresh++
                                }
                            }.padding(16.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(sink.label, style = MaterialTheme.typography.titleMedium,
                                color = MaterialTheme.colorScheme.onSurface)
                            Text(sink.kind.replaceFirstChar { it.uppercase() },
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        if (isDefault) {
                            io.github.pandaakira.apppanda.ui.components.StatusPill(
                                "En uso", LocalPandaColors.current.green)
                        }
                    }
                }
            }
        }

        item { io.github.pandaakira.apppanda.ui.components.ActionResultBanner(exec) }
    }
}
