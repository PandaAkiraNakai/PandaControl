package io.github.pandaakira.apppanda.ui.more

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items as gridItems
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.models.ConsolaEstado
import io.github.pandaakira.apppanda.data.models.Game
import io.github.pandaakira.apppanda.data.models.NiriOutput
import io.github.pandaakira.apppanda.data.models.RunningGame
import io.github.pandaakira.apppanda.ui.components.ActionResultBanner
import io.github.pandaakira.apppanda.ui.components.ConfirmDialog
import io.github.pandaakira.apppanda.ui.components.EmptyState
import io.github.pandaakira.apppanda.ui.components.ErrorCard
import io.github.pandaakira.apppanda.ui.components.LoadingCard
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.PollingEffect
import io.github.pandaakira.apppanda.ui.components.ScreenHeader
import io.github.pandaakira.apppanda.ui.components.pandaSurface
import io.github.pandaakira.apppanda.ui.components.rememberActionExecutor
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import io.github.pandaakira.apppanda.ui.theme.LocalPandaShapes
import io.github.pandaakira.apppanda.ui.theme.PandaIcons
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

// ─── Juegos: la biblioteca de Steam del PC, con sus carátulas ────────────────

/** Proporción de la carátula vertical de Steam (600×900). */
private const val COVER_RATIO = 2f / 3f

@Composable
fun GamesScreen(app: PandaApp) {
    val api by app.repository.api.collectAsState()
    var games by remember(api) { mutableStateOf<List<Game>?>(null) }
    var running by remember(api) { mutableStateOf<RunningGame?>(null) }
    var runningRefresh by remember { mutableIntStateOf(0) }
    var confirmClose by remember { mutableStateOf(false) }
    var error by remember(api) { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val exec = rememberActionExecutor { api }

    PollingEffect(
        api = api, intervalMs = 30_000,
        onResult = { games = it.games },
        onError = { error = it },
    ) { it.games() }

    PollingEffect(
        api = api, key = runningRefresh, intervalMs = 5_000,
        onResult = { running = it }, onError = {},
    ) { runCatching { it.runningGame().running }.getOrNull() }

    var consola by remember(api) { mutableStateOf(ConsolaEstado()) }
    var consolaRefresh by remember { mutableIntStateOf(0) }
    var confirmExit by remember { mutableStateOf(false) }
    var monitors by remember(api) { mutableStateOf<List<NiriOutput>?>(null) }

    PollingEffect(
        api = api, key = consolaRefresh, intervalMs = 5_000,
        onResult = { consola = it }, onError = {},
    ) { runCatching { it.consolaEstado() }.getOrDefault(ConsolaEstado()) }

    if (confirmExit) {
        ConfirmDialog(
            title = "¿Volver al escritorio?",
            message = "Se cierra el modo consola. Si hay un juego abierto, se cerrará " +
                "y podrías perder el progreso sin guardar.",
            confirmLabel = "Volver",
            onConfirm = {
                confirmExit = false
                exec.run("Volver al escritorio") { it.consolaActivar("salir") }
                scope.launch { delay(6000); consolaRefresh++ }
            },
            onDismiss = { confirmExit = false },
        )
    }

    monitors?.let { outputs ->
        MonitorPickerDialog(
            outputs = outputs,
            onPick = { o ->
                monitors = null
                exec.run("Modo consola en ${o.label.ifBlank { o.name }}") { it.consolaActivar(o.name) }
                scope.launch { delay(8000); consolaRefresh++ }
            },
            onDismiss = { monitors = null },
        )
    }

    val covers = rememberGameCovers(api, games)

    if (confirmClose) {
        ConfirmDialog(
            title = "¿Cerrar el juego?",
            message = "«${running?.name ?: "El juego"}» se cerrará de inmediato. " +
                "Podrías perder el progreso que no hayas guardado.",
            confirmLabel = "Cerrar juego",
            onConfirm = {
                confirmClose = false
                exec.run("Cerrar ${running?.name?.take(18) ?: "juego"}") { it.closeGame() }
                scope.launch { delay(1500); runningRefresh++ }
            },
            onDismiss = { confirmClose = false },
        )
    }

    // Tres carátulas por fila; dos si la letra del sistema está agrandada,
    // para que el nombre no quede en una columna angosta.
    val columns = if (LocalDensity.current.fontScale > 1.15f) 2 else 3

    Column(Modifier.fillMaxSize().padding(horizontal = 16.dp, vertical = 12.dp)) {
        ScreenHeader(
            "Juegos",
            games?.let { list ->
                val externos = list.count { it.shortcut }
                when {
                    list.isEmpty() -> null
                    externos == 0 -> "${list.size} juegos de Steam"
                    else -> "${list.size - externos} de Steam · $externos externos"
                }
            } ?: "Toca uno para abrirlo en el PC",
        )
        Spacer(Modifier.height(8.dp))
        if (consola.active) {
            Button(
                onClick = { confirmExit = true },
                enabled = !exec.busy,
                modifier = Modifier.fillMaxWidth(),
            ) { Text("Volver a modo escritorio") }
            Spacer(Modifier.height(12.dp))
        } else if (consola.available && running == null) {
            Button(
                onClick = {
                    val current = api ?: return@Button
                    scope.launch {
                        monitors = runCatching { current.screens().outputs }.getOrDefault(emptyList())
                    }
                },
                enabled = !exec.busy,
                modifier = Modifier.fillMaxWidth(),
            ) { Text("Modo consola") }
            Spacer(Modifier.height(12.dp))
        }
        running?.let { r ->
            // Un juego que no es de Steam figura en curso con su id corto.
            val game = games?.firstOrNull { it.appid == r.appid || it.shortcutId == r.appid }
            NowPlayingCard(
                name = r.name,
                cover = game?.let { covers[it.appid] },
                enabled = !exec.busy,
                onClose = { confirmClose = true },
            )
            Spacer(Modifier.height(12.dp))
        }
        val list = games
        when {
            api == null -> EmptyState(
                "Conecta un PC en Sistema, Ajustes para ver sus juegos.",
                icon = PandaIcons.computer,
            )
            error != null && list == null -> ErrorCard(error!!)
            list == null -> LoadingCard()
            list.isEmpty() -> EmptyState(
                "No se encontraron juegos instalados en la biblioteca de Steam.",
                icon = PandaIcons.sportsEsports,
            )
            else -> LazyVerticalGrid(
                columns = GridCells.Fixed(columns),
                verticalArrangement = Arrangement.spacedBy(10.dp),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                modifier = Modifier.weight(1f),
            ) {
                gridItems(list, key = { it.appid }) { g ->
                    GameTile(g, cover = covers[g.appid], enabled = !exec.busy) {
                        exec.run("Abrir ${g.name.take(24)}") { it.launchGame(g.appid) }
                    }
                }
            }
        }
        ActionResultBanner(exec)
    }
}

@Composable
private fun MonitorPickerDialog(
    outputs: List<NiriOutput>,
    onPick: (NiriOutput) -> Unit,
    onDismiss: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = {
            Text(
                "¿En qué monitor?",
                style = MaterialTheme.typography.titleLarge,
                color = MaterialTheme.colorScheme.onSurface,
            )
        },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    if (outputs.isEmpty()) "No se pudo leer la lista de monitores del PC."
                    else "Se cierra el escritorio con todo lo que tengas abierto. " +
                        "El audio pasa a la TV o a los parlantes según lo que elijas.",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                outputs.forEach { o ->
                    OutlinedButton(onClick = { onPick(o) }, modifier = Modifier.fillMaxWidth()) {
                        Text("${o.label.ifBlank { o.name }} · ${o.name}")
                    }
                }
            }
        },
        confirmButton = {},
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancelar") } },
        containerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
    )
}

/** El juego en curso: su carátula en chico, el nombre y el botón de cerrar. */
@Composable
private fun NowPlayingCard(
    name: String,
    cover: ImageBitmap?,
    enabled: Boolean,
    onClose: () -> Unit,
) {
    PandaCard(title = "JUGANDO AHORA", accent = LocalPandaColors.current.green, highlight = true) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            if (cover != null) {
                Image(
                    bitmap = cover,
                    contentDescription = null,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier
                        .width(48.dp)
                        .aspectRatio(COVER_RATIO)
                        .clip(RoundedCornerShape(LocalPandaShapes.current.cornerSmall.coerceAtMost(8.dp))),
                )
                Spacer(Modifier.width(12.dp))
            }
            Text(
                name,
                style = MaterialTheme.typography.titleMedium,
                color = MaterialTheme.colorScheme.onSurface,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
        }
        Spacer(Modifier.height(10.dp))
        Button(
            onClick = onClose,
            enabled = enabled,
            modifier = Modifier.fillMaxWidth(),
            colors = ButtonDefaults.buttonColors(
                containerColor = MaterialTheme.colorScheme.error.copy(alpha = 0.25f),
                contentColor = MaterialTheme.colorScheme.error,
            ),
        ) { Text("Cerrar juego") }
    }
}

/**
 * Baldosa de un juego: la carátula arriba y, debajo, el nombre y de dónde
 * viene. El nombre va siempre en texto, aunque la carátula ya lo traiga
 * dibujado: es lo que lee el lector de pantalla y lo único que hay mientras
 * la imagen carga o si el juego no tiene una.
 */
@Composable
private fun GameTile(
    g: Game,
    cover: ImageBitmap?,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .pandaSurface()
            .clickable(enabled = enabled, onClickLabel = "Abrir juego", role = Role.Button, onClick = onClick),
    ) {
        Box(
            Modifier
                .fillMaxWidth()
                .aspectRatio(COVER_RATIO)
                .background(MaterialTheme.colorScheme.surfaceVariant),
            contentAlignment = Alignment.Center,
        ) {
            if (cover != null) {
                Image(
                    bitmap = cover,
                    contentDescription = null,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxSize(),
                )
            } else {
                Icon(
                    PandaIcons.sportsEsports,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.size(32.dp),
                )
            }
        }
        Column(Modifier.padding(horizontal = 8.dp, vertical = 8.dp)) {
            Text(
                g.name,
                style = MaterialTheme.typography.labelLarge,
                color = MaterialTheme.colorScheme.onSurface,
                // Siempre dos renglones: las baldosas de una fila quedan parejas.
                minLines = 2,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            Spacer(Modifier.height(4.dp))
            Text(
                if (g.shortcut) "EXTERNO" else "STEAM",
                style = MaterialTheme.typography.labelSmall,
                color = if (g.shortcut) LocalPandaColors.current.orange
                        else MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}
