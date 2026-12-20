package io.github.pandaakira.apppanda.ui.settings

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.Settings as AndroidSettings
import android.widget.Toast
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.enlace.NotifListener
import io.github.pandaakira.apppanda.enlace.PortapapelesVigia
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Ajustes del Enlace: lo que antes hacía KDE Connect. */
@Composable
fun EnlaceCard(app: PandaApp) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    val lifecycleOwner = LocalLifecycleOwner.current
    val colors = LocalPandaColors.current

    val notifsOn by app.settings.enlaceNotifs.collectAsState(initial = true)
    val clipOn by app.settings.enlaceClipAuto.collectAsState(initial = true)
    val llamadasOn by app.settings.enlaceLlamadas.collectAsState(initial = true)
    val excluidas by app.settings.enlaceExcluidas.collectAsState(initial = emptySet())
    val pushOn by app.settings.pushEnabled.collectAsState(initial = false)

    fun telefonoOk() = ContextCompat.checkSelfPermission(ctx, Manifest.permission.READ_PHONE_STATE) ==
        PackageManager.PERMISSION_GRANTED

    var listenerOk by remember { mutableStateOf(NotifListener.permitido(ctx)) }
    var logsOk by remember { mutableStateOf(PortapapelesVigia.tieneReadLogs(ctx)) }
    var overlayOk by remember { mutableStateOf(PortapapelesVigia.tieneOverlay(ctx)) }
    var telOk by remember { mutableStateOf(telefonoOk()) }
    var bleOk by remember { mutableStateOf(io.github.pandaakira.apppanda.enlace.BalizaBle.permitido(ctx)) }
    var verApps by remember { mutableStateOf(false) }

    DisposableEffect(lifecycleOwner) {
        val obs = LifecycleEventObserver { _, ev ->
            if (ev == Lifecycle.Event.ON_RESUME) {
                listenerOk = NotifListener.permitido(ctx)
                val antesClip = logsOk && overlayOk
                logsOk = PortapapelesVigia.tieneReadLogs(ctx)
                overlayOk = PortapapelesVigia.tieneOverlay(ctx)
                // Recién se dio el permiso: arrancar el vigía sin reiniciar la app.
                if (!antesClip && logsOk && overlayOk) app.enlaceServicio?.reiniciarVigias()
                bleOk = io.github.pandaakira.apppanda.enlace.BalizaBle.permitido(ctx)
                val antes = telOk
                telOk = telefonoOk()
                if (telOk && !antes) app.enlaceServicio?.reiniciarVigias()
            }
        }
        lifecycleOwner.lifecycle.addObserver(obs)
        onDispose { lifecycleOwner.lifecycle.removeObserver(obs) }
    }

    PandaCard(title = "ENLACE CON TUS PCS") {
        Text(
            "Avisos, notificaciones, portapapeles, archivos, música y buscar el celu. Reemplaza a KDE Connect y usa la misma conexión por Tailscale.",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        if (!pushOn) {
            Spacer(Modifier.height(6.dp))
            Text(
                "Activa los avisos del PC en el celular (arriba): el Enlace funciona con esa conexión.",
                style = MaterialTheme.typography.labelSmall,
                color = colors.yellow,
            )
        }

        Spacer(Modifier.height(10.dp))
        Fila("Notificaciones del celu en el PC", notifsOn) { v ->
            scope.launch { app.settings.setEnlaceNotifs(v) }
        }
        Permiso("Acceso a las notificaciones", listenerOk) {
            ctx.startActivity(Intent(AndroidSettings.ACTION_NOTIFICATION_LISTENER_SETTINGS))
        }

        Spacer(Modifier.height(10.dp))
        Fila("Portapapeles automático celu → PC", clipOn) { v ->
            scope.launch {
                app.settings.setEnlaceClipAuto(v)
                app.enlaceServicio?.reiniciarVigias()
            }
        }
        Permiso("Mostrar sobre otras apps", overlayOk) {
            ctx.startActivity(
                Intent(AndroidSettings.ACTION_MANAGE_OVERLAY_PERMISSION, Uri.parse("package:${ctx.packageName}")),
            )
        }
        if (!logsOk) {
            Text(
                "Falta leer el registro del sistema. Se da una sola vez desde el PC:",
                style = MaterialTheme.typography.bodySmall,
                color = colors.yellow,
            )
            Text(
                "adb shell pm grant ${ctx.packageName} android.permission.READ_LOGS",
                style = MaterialTheme.typography.bodySmall,
                fontFamily = FontFamily.Monospace,
                color = MaterialTheme.colorScheme.onSurface,
            )
        } else {
            Permiso("Leer el registro del sistema (adb)", true) {}
        }
        Text(
            "Cada vez que la app arranca (al actualizarla o reiniciar el celu), Android pregunta si puede acceder a los registros del dispositivo: elige \"Permitir\". Si dices que no, apaga y enciende este interruptor para que vuelva a preguntar.",
            style = MaterialTheme.typography.labelSmall,
            color = colors.yellow,
        )
        Text(
            "Sin estos permisos queda el envío manual: el atajo \"Portapapeles al PC\" de Ajustes rápidos o la acción de la notificación de Panda Control.",
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )

        Spacer(Modifier.height(10.dp))
        Fila("Pausar la música del PC en llamadas", llamadasOn) { v ->
            scope.launch {
                app.settings.setEnlaceLlamadas(v)
                app.enlaceServicio?.reiniciarVigias()
            }
        }
        Permiso("Estado de las llamadas", telOk) {
            @Suppress("DEPRECATION")
            (ctx as? Activity)?.requestPermissions(arrayOf(Manifest.permission.READ_PHONE_STATE), 1)
        }

        Spacer(Modifier.height(10.dp))
        Text(
            "Baliza Bluetooth de proximidad: el PC sabe que estás cerca aunque el celu no use el Wi-Fi.",
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurface,
        )
        Permiso("Dispositivos cercanos (Bluetooth)", bleOk) {
            @Suppress("DEPRECATION")
            (ctx as? Activity)?.requestPermissions(arrayOf(Manifest.permission.BLUETOOTH_ADVERTISE), 2)
        }

        Spacer(Modifier.height(12.dp))
        OutlinedButton(
            onClick = {
                scope.launch {
                    val n = app.enlace.aTodos { _, api -> api.enlaceSonar() }
                    Toast.makeText(
                        ctx,
                        when (n) {
                            0 -> "Ningún PC respondió"
                            1 -> "Sonando en 1 PC"
                            else -> "Sonando en $n PCs"
                        },
                        Toast.LENGTH_SHORT,
                    ).show()
                }
            },
            modifier = Modifier.fillMaxWidth(),
        ) { Text("Hacer sonar mis PCs") }

        Spacer(Modifier.height(8.dp))
        TextButton(onClick = { verApps = !verApps }) {
            Text(if (verApps) "Ocultar apps excluidas" else "Apps cuyas notificaciones no van al PC (${excluidas.size})")
        }
        if (verApps) AppsExcluidas(app, excluidas)
    }
}

@Composable
private fun Fila(label: String, checked: Boolean, onChange: (Boolean) -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            label,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurface,
            modifier = Modifier.weight(1f),
        )
        Switch(checked = checked, onCheckedChange = onChange)
    }
}

@Composable
private fun Permiso(label: String, ok: Boolean, onPedir: () -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(start = 8.dp)) {
        Text(
            label,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f),
        )
        if (ok) {
            Text("Listo", style = MaterialTheme.typography.bodySmall, color = LocalPandaColors.current.green)
        } else {
            TextButton(onClick = onPedir) { Text("Dar permiso") }
        }
    }
}

private data class AppInfo(val pkg: String, val nombre: String)

@Composable
private fun AppsExcluidas(app: PandaApp, excluidas: Set<String>) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    var apps by remember { mutableStateOf<List<AppInfo>?>(null) }
    androidx.compose.runtime.LaunchedEffect(Unit) {
        apps = withContext(Dispatchers.IO) {
            val pm = ctx.packageManager
            val i = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
            pm.queryIntentActivities(i, 0)
                .map { AppInfo(it.activityInfo.packageName, it.loadLabel(pm).toString()) }
                .distinctBy { it.pkg }
                .filter { it.pkg != ctx.packageName }
                .sortedBy { it.nombre.lowercase() }
        }
    }
    val lista = apps
    if (lista == null) {
        Text("Cargando apps…", style = MaterialTheme.typography.bodySmall)
        return
    }
    Column {
        lista.forEach { a ->
            val excl = a.pkg in excluidas
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier.fillMaxWidth().clickable {
                    scope.launch { app.settings.setEnlaceExcluida(a.pkg, !excl) }
                },
            ) {
                Checkbox(checked = excl, onCheckedChange = { v ->
                    scope.launch { app.settings.setEnlaceExcluida(a.pkg, v) }
                })
                Text(a.nombre, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurface)
            }
        }
    }
}
