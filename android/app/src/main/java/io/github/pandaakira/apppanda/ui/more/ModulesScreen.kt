package io.github.pandaakira.apppanda.ui.more

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.ui.components.IconBadge
import io.github.pandaakira.apppanda.ui.components.ScreenHeader
import io.github.pandaakira.apppanda.ui.components.SectionLabel
import io.github.pandaakira.apppanda.ui.components.pandaSurface
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import io.github.pandaakira.apppanda.ui.theme.PandaIcons

// ─── Pestaña Sistema: accesos a las herramientas de administración ───────────

private class ModuleEntry(
    val route: String,
    val label: String,
    val icon: ImageVector,
    val color: Color,
)

/**
 * Las herramientas van agrupadas por para qué sirven (manejar el equipo, tus
 * cosas y la propia app), no en una sola grilla de once botones iguales donde
 * había que leerlos todos para encontrar uno. Ajustes es una baldosa más: ya
 * no hay un engranaje suelto arriba.
 */
@Composable
fun ModulesScreen(onNavigate: (String) -> Unit) {
    val c = LocalPandaColors.current
    val groups = listOf(
        "EL PC" to listOf(
            ModuleEntry("power", "Energía", PandaIcons.powerSettingsNew, c.red),
            ModuleEntry("updates", "Actualizar", PandaIcons.systemUpdate, c.green),
            ModuleEntry("services", "Servicios", PandaIcons.tune, c.cyan),
            ModuleEntry("docker", "Docker", PandaIcons.inventory2, c.cyan),
            ModuleEntry("network", "Red local", PandaIcons.wifi, c.green),
            ModuleEntry("terminal", "Terminal", PandaIcons.terminal, c.cyan),
        ),
        "TUS COSAS" to listOf(
            ModuleEntry("files", "Archivos", PandaIcons.folder, c.yellow),
            ModuleEntry("pedidos", "Pedidos", PandaIcons.checklist, c.yellow),
            ModuleEntry("memorias", "Memorias", PandaIcons.psychology, c.magenta),
            ModuleEntry("vps", "Servidores", PandaIcons.cloud, c.orange),
        ),
        "LA APP" to listOf(
            ModuleEntry("temas", "Temas", PandaIcons.palette, c.magenta),
            ModuleEntry("settings", "Ajustes", PandaIcons.settings, c.cyan),
        ),
    )

    // Con la letra del sistema agrandada, dos columnas parten los nombres
    // ("Actualiza-r"): se pasa a una sola.
    val columns = if (LocalDensity.current.fontScale > 1.15f) 1 else 2

    LazyColumn(
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
        modifier = Modifier.fillMaxSize(),
    ) {
        item {
            ScreenHeader("Sistema", "Administra el PC y la app")
        }
        groups.forEach { (title, entries) ->
            item(key = title) { SectionLabel(title) }
            entries.chunked(columns).forEach { row ->
                item(key = row.first().route) {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        row.forEach { e ->
                            ModuleTile(e, Modifier.weight(1f)) { onNavigate(e.route) }
                        }
                        if (row.size < columns) Spacer(Modifier.weight(1f))
                    }
                }
            }
        }
    }
}

@Composable
private fun ModuleTile(entry: ModuleEntry, modifier: Modifier, onClick: () -> Unit) {
    Row(
        modifier
            .pandaSurface()
            .clickable(role = Role.Button, onClick = onClick)
            .heightIn(min = 64.dp)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        IconBadge(entry.icon, entry.color)
        Spacer(Modifier.width(12.dp))
        Text(
            entry.label,
            style = MaterialTheme.typography.titleSmall,
            color = MaterialTheme.colorScheme.onSurface,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
