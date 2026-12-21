package io.github.pandaakira.apppanda.ui.media

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.ui.components.NavRow
import io.github.pandaakira.apppanda.ui.components.ScreenHeader
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import io.github.pandaakira.apppanda.ui.theme.PandaIcons

/**
 * Pestaña Control: lo que se maneja de la sesión del PC. Una fila por
 * herramienta, con una línea que dice para qué sirve en palabras simples.
 * Los comandos del gestor de ventanas viven dentro de "Mouse y teclado".
 */
@Composable
fun MediaTabScreen(app: PandaApp, onNavigate: (String) -> Unit) {
    val c = LocalPandaColors.current
    LazyColumn(
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
        modifier = Modifier.fillMaxSize(),
    ) {
        item { ScreenHeader("Control", "Maneja lo que pasa en la pantalla del PC") }
        item {
            NavRow(
                PandaIcons.desktopWindows, "Transmitir",
                "Ve y controla el escritorio del PC en el celular con Moonlight",
                tint = c.cyan,
            ) { onNavigate("stream") }
        }
        item {
            NavRow(
                PandaIcons.playCircle, "Reproductor",
                "Pausa, adelanta y cambia el volumen o la salida de audio",
                tint = c.magenta,
            ) { onNavigate("media") }
        }
        item {
            NavRow(
                PandaIcons.mouse, "Mouse y teclado",
                "Mueve el cursor, escribe y lanza atajos desde el celular",
                tint = c.green,
            ) { onNavigate("input") }
        }
        item {
            NavRow(
                PandaIcons.tv, "Pantallas",
                "Enciende o apaga monitores y aplica escenas",
                tint = c.cyan,
            ) { onNavigate("displays") }
        }
        item {
            NavRow(
                PandaIcons.apps, "Apps",
                "Abre programas en el escritorio del PC",
                tint = c.yellow,
            ) { onNavigate("apps") }
        }
        item {
            NavRow(
                PandaIcons.sportsEsports, "Juegos",
                "Lanza un juego de tu biblioteca de Steam",
                tint = c.orange,
            ) { onNavigate("games") }
        }
    }
}
