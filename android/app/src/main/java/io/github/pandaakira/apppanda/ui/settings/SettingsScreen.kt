package io.github.pandaakira.apppanda.ui.settings
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.size
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings as AndroidSettings
import androidx.compose.runtime.DisposableEffect
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.clickable
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.NotifCategory
import io.github.pandaakira.apppanda.data.NotifGroup
import io.github.pandaakira.apppanda.data.PandaApi
import io.github.pandaakira.apppanda.data.WakeOnLan
import io.github.pandaakira.apppanda.data.Profile
import io.github.pandaakira.apppanda.service.AlertsService
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.ScreenHeader
import io.github.pandaakira.apppanda.ui.theme.PandaIcons
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
fun SettingsScreen(app: PandaApp) {
    Column(
        modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        ScreenHeader("Ajustes", "Tus PCs, las notificaciones y los permisos de la app")

        // ─── Perfiles (selector multi-PC) ─────────────────────────────────
        ProfilesCard(app = app)

        // ─── Notificaciones push ─────────────────────────────────────────
        PushNotificationsCard(app = app)

        // ─── Enlace (reemplazo de KDE Connect) ───────────────────────────
        EnlaceCard(app = app)

        // ─── Qué notificar (filtro por categoría) ────────────────────────
        NotificationFilterCard(app = app)

        // ─── Permisos del sistema ────────────────────────────────────────
        PermissionsCard()

        // ─── Acerca de ───────────────────────────────────────────────────
        PandaCard(title = "ACERCA DE", accent = MaterialTheme.colorScheme.onSurfaceVariant) {
            Text(
                "Panda Control: maneja tus PCs con Linux desde el celular.",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurface,
            )
            Text(
                "Se conecta solo por tu red de Tailscale, con un token por PC. No pasa por servidores de terceros.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }

        Spacer(Modifier.height(8.dp))
    }
}

/** Selector multi-PC: lista de perfiles, cuál está activo, alta/edición/baja.
 *  El perfil activo es el que alimenta `settings.config`, así que cambiarlo
 *  reconecta toda la app (API + SSE) al otro backend. */
@Composable
private fun ProfilesCard(app: PandaApp) {
    val profiles by app.settings.profiles.collectAsState(initial = emptyList())
    val activeId by app.settings.activeProfileId.collectAsState(initial = "")
    val scope = rememberCoroutineScope()
    // null = mostrando la lista; Profile con id "" = alta; con id = edición.
    var editing by remember { mutableStateOf<Profile?>(null) }

    PandaCard(title = "TUS PCS") {
        Text(
            "Cada PC que controlas con la app. Elige uno para que las pantallas muestren ese equipo.",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Spacer(Modifier.height(8.dp))

        if (profiles.isEmpty()) {
            Text(
                "Todavía no hay ningún PC. Agrega el primero.",
                style = MaterialTheme.typography.bodyMedium,
                color = LocalPandaColors.current.yellow,
            )
        } else {
            profiles.forEach { p ->
                ProfileRow(
                    profile = p,
                    active = p.id == activeId,
                    onSelect = { scope.launch { app.settings.setActiveProfile(p.id) } },
                    onEdit = { editing = p },
                    onDelete = { scope.launch { app.settings.deleteProfile(p.id) } },
                )
            }
        }

        Spacer(Modifier.height(8.dp))
        OutlinedButton(
            onClick = { editing = Profile(id = "", name = "", baseUrl = "") },
            modifier = Modifier.fillMaxWidth(),
        ) {
            Icon(PandaIcons.add, contentDescription = null, modifier = Modifier.size(18.dp))
            Spacer(Modifier.width(8.dp))
            Text("Agregar un PC")
        }
    }

    editing?.let { prof ->
        ProfileEditorCard(
            initial = prof,
            onDismiss = { editing = null },
            onSave = { saved ->
                scope.launch {
                    app.settings.upsertProfile(saved)
                    editing = null
                }
            },
        )
    }
}

@Composable
private fun ProfileRow(
    profile: Profile,
    active: Boolean,
    onSelect: () -> Unit,
    onEdit: () -> Unit,
    onDelete: () -> Unit,
) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().padding(vertical = 2.dp),
    ) {
        RadioButton(selected = active, onClick = onSelect)
        Column(modifier = Modifier.weight(1f).clickable { onSelect() }) {
            Text(
                profile.name.ifBlank { "Sin nombre" },
                style = MaterialTheme.typography.titleSmall,
                color = if (active) LocalPandaColors.current.green else MaterialTheme.colorScheme.onSurface,
            )
            Text(
                profile.baseUrl.removePrefix("http://").ifBlank { "Sin dirección" },
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        TextButton(onClick = onEdit) { Text("Editar") }
        TextButton(onClick = onDelete) {
            Text("Borrar", color = LocalPandaColors.current.red)
        }
    }
}

/** Editor de un perfil (alta o edición). Separa baseUrl en host + puerto para
 *  la UI y lo recompone al guardar; permite probar la conexión antes. */
@Composable
private fun ProfileEditorCard(
    initial: Profile,
    onDismiss: () -> Unit,
    onSave: (Profile) -> Unit,
) {
    val scope = rememberCoroutineScope()
    // Anclados a initial.id: si se cambia de perfil objetivo con el editor
    // abierto, los campos se reinician al del nuevo perfil.
    var name by remember(initial.id) { mutableStateOf(initial.name) }
    var host by remember(initial.id) { mutableStateOf("") }
    var port by remember(initial.id) { mutableStateOf("8890") }
    var token by remember(initial.id) { mutableStateOf(initial.token) }
    var tokenVisible by remember(initial.id) { mutableStateOf(false) }
    var wolMac by remember(initial.id) { mutableStateOf(initial.wolMac) }
    var testResult by remember(initial.id) { mutableStateOf<String?>(null) }
    var testOk by remember(initial.id) { mutableStateOf<Boolean?>(null) }
    var busy by remember(initial.id) { mutableStateOf(false) }

    LaunchedEffect(initial.id) {
        val m = Regex("""https?://([^:/]+)(?::(\d+))?""").matchEntire(initial.baseUrl)
        if (m != null) {
            host = m.groupValues[1]
            port = m.groupValues[2].ifBlank { "8890" }
        }
    }

    fun computeBaseUrl() = "http://${host.trim()}:${port.trim().ifBlank { "8890" }}"

    PandaCard(
        title = if (initial.id.isBlank()) "NUEVO PC" else "EDITAR PC",
        accent = LocalPandaColors.current.cyan,
    ) {
        OutlinedTextField(
            value = name, onValueChange = { name = it },
            label = { Text("Nombre") },
            placeholder = { Text("Torre, Laptop…") },
            singleLine = true,
            modifier = Modifier.fillMaxWidth(),
        )
        Spacer(Modifier.height(8.dp))
        OutlinedTextField(
            value = host, onValueChange = { host = it },
            label = { Text("Host") },
            placeholder = { Text("100.64.0.5") },
            supportingText = { Text("La IP de Tailscale del PC") },
            singleLine = true,
            modifier = Modifier.fillMaxWidth(),
        )
        Spacer(Modifier.height(8.dp))
        OutlinedTextField(
            value = port, onValueChange = { port = it.filter { c -> c.isDigit() } },
            label = { Text("Puerto") },
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
            modifier = Modifier.fillMaxWidth(),
        )
        Spacer(Modifier.height(8.dp))
        OutlinedTextField(
            value = token, onValueChange = { token = it },
            label = { Text("Token de acceso") },
            singleLine = true,
            visualTransformation = if (tokenVisible) VisualTransformation.None
                                   else PasswordVisualTransformation(),
            trailingIcon = {
                IconButton(onClick = { tokenVisible = !tokenVisible }) {
                    Icon(
                        if (tokenVisible) PandaIcons.visibilityOff else PandaIcons.visibility,
                        contentDescription = if (tokenVisible) "Ocultar token" else "Mostrar token",
                    )
                }
            },
            modifier = Modifier.fillMaxWidth(),
        )
        Spacer(Modifier.height(8.dp))
        OutlinedTextField(
            value = wolMac, onValueChange = { wolMac = it.trim() },
            label = { Text("MAC para encender (Wake-on-LAN)") },
            placeholder = { Text("Se detecta sola con el PC encendido") },
            singleLine = true,
            isError = wolMac.isNotBlank() && !WakeOnLan.isValidMac(wolMac),
            trailingIcon = {
                TextButton(
                    onClick = {
                        busy = true; testResult = null; testOk = null
                        scope.launch {
                            val api = PandaApi(computeBaseUrl(), token.trim())
                            try {
                                val info = withContext(Dispatchers.IO) { api.wolInfo() }
                                val iface = info.interfaces.firstOrNull()
                                if (iface != null) {
                                    wolMac = iface.mac
                                    testOk = true
                                    testResult = "MAC de ${iface.name}: ${iface.mac}"
                                } else {
                                    testOk = false
                                    testResult = "El PC no tiene tarjeta de red por cable."
                                }
                            } catch (e: Exception) {
                                testOk = false
                                testResult = "No se pudo detectar. Revisa que el PC esté encendido y con el servicio al día."
                            } finally {
                                api.close(); busy = false
                            }
                        }
                    },
                    enabled = !busy && host.isNotBlank(),
                ) { Text("Detectar") }
            },
            modifier = Modifier.fillMaxWidth(),
        )
        Spacer(Modifier.height(8.dp))
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton(
                onClick = {
                    busy = true; testResult = null; testOk = null
                    scope.launch {
                        val api = PandaApi(computeBaseUrl(), token.trim())
                        try {
                            val sys = withContext(Dispatchers.IO) { api.systemStatus() }
                            testOk = true
                            testResult = "Conectado con ${sys.hostname} (${sys.cpu.cores} núcleos)."
                        } catch (e: Exception) {
                            testOk = false
                            val raw = e.message?.take(160) ?: e::class.simpleName.orEmpty()
                            testResult = io.github.pandaakira.apppanda.ui.components.friendlyError(raw) ?: raw
                        } finally {
                            api.close(); busy = false
                        }
                    }
                },
                enabled = !busy && host.isNotBlank(),
                modifier = Modifier.weight(1f),
            ) { Text(if (busy) "Probando…" else "Probar") }
            Button(
                onClick = {
                    onSave(
                        initial.copy(
                            id = initial.id.ifBlank { Profile.newId() },
                            name = name.trim().ifBlank { host.trim() },
                            baseUrl = computeBaseUrl(),
                            token = token.trim(),
                            wolMac = wolMac.takeIf { WakeOnLan.isValidMac(it) }
                                ?.let { WakeOnLan.normalizeMac(it) }.orEmpty(),
                        )
                    )
                },
                enabled = !busy && host.isNotBlank() &&
                    (wolMac.isBlank() || WakeOnLan.isValidMac(wolMac)),
                modifier = Modifier.weight(1f),
            ) { Text("Guardar") }
        }
        Spacer(Modifier.height(4.dp))
        TextButton(onClick = onDismiss) { Text("Cancelar") }
        testResult?.let {
            Spacer(Modifier.height(4.dp))
            Text(
                it,
                style = MaterialTheme.typography.bodyMedium,
                color = when (testOk) {
                    true -> LocalPandaColors.current.green
                    false -> LocalPandaColors.current.red
                    else -> MaterialTheme.colorScheme.onSurface
                },
            )
        }
    }
}

@Composable
private fun PushNotificationsCard(app: PandaApp) {
    val context = LocalContext.current
    val pushEnabled by app.settings.pushEnabled.collectAsState(initial = false)
    val scope = rememberCoroutineScope()
    val lifecycleOwner = LocalLifecycleOwner.current
    var waitingForPermission by remember { mutableStateOf(false) }

    fun notifGranted() = Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
        ContextCompat.checkSelfPermission(
            context, Manifest.permission.POST_NOTIFICATIONS,
        ) == PackageManager.PERMISSION_GRANTED

    // Activa el push si el usuario vuelve con el permiso ya concedido.
    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME && waitingForPermission) {
                waitingForPermission = false
                if (notifGranted()) {
                    scope.launch {
                        app.settings.setPushEnabled(true)
                        AlertsService.start(context)
                    }
                }
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    PandaCard(title = "NOTIFICACIONES") {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(modifier = Modifier.weight(1f).padding(end = 8.dp)) {
                Text(
                    "Avisos del PC en el celular",
                    style = MaterialTheme.typography.titleMedium,
                    color = MaterialTheme.colorScheme.onSurface,
                )
                Text(
                    "Deja la app conectada en segundo plano para avisarte de alertas de CPU, RAM o temperatura, servicios caídos y arranques del PC.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Switch(
                checked = pushEnabled,
                onCheckedChange = { wanted ->
                    if (wanted) {
                        if (notifGranted()) {
                            scope.launch {
                                app.settings.setPushEnabled(true)
                                AlertsService.start(context)
                            }
                        } else if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                            waitingForPermission = true
                            // Usamos requestPermissions directo para evitar el bug de
                            // ActivityResultRegistry con requestCode > 16 bits en Honor/EMUI.
                            @Suppress("DEPRECATION")
                            (context as? Activity)?.requestPermissions(
                                arrayOf(Manifest.permission.POST_NOTIFICATIONS), 0,
                            )
                        }
                    } else {
                        scope.launch {
                            app.settings.setPushEnabled(false)
                            AlertsService.stop(context)
                        }
                    }
                },
            )
        }
    }
}

@Composable
private fun NotificationFilterCard(app: PandaApp) {
    val muted by app.settings.mutedNotifs.collectAsState(initial = emptySet())
    val pushEnabled by app.settings.pushEnabled.collectAsState(initial = false)
    val scope = rememberCoroutineScope()

    PandaCard(title = "QUÉ NOTIFICAR") {
        Text(
            "Elige de qué quieres que te avise. Los pedidos de sudo llegan siempre.",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        if (!pushEnabled) {
            Spacer(Modifier.height(6.dp))
            Text(
                "Activa los avisos de arriba para que esto tenga efecto.",
                style = MaterialTheme.typography.labelSmall,
                color = LocalPandaColors.current.yellow,
            )
        }
        NotifGroup.entries.forEach { group ->
            Spacer(Modifier.height(12.dp))
            Text(
                group.label.uppercase(),
                style = MaterialTheme.typography.labelSmall,
                color = LocalPandaColors.current.cyan,
            )
            Spacer(Modifier.height(2.dp))
            NotifCategory.entries.filter { it.group == group }.forEach { cat ->
                NotifToggleRow(
                    label = cat.label,
                    checked = cat.id !in muted,
                    enabled = pushEnabled,
                ) { wanted ->
                    scope.launch { app.settings.setNotifEnabled(cat.id, wanted) }
                }
            }
        }
    }
}

@Composable
private fun NotifToggleRow(
    label: String,
    checked: Boolean,
    enabled: Boolean,
    onChange: (Boolean) -> Unit,
) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            label,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurface,
            modifier = Modifier.weight(1f),
        )
        Switch(checked = checked, enabled = enabled, onCheckedChange = onChange)
    }
}

@Composable
private fun PermissionsCard() {
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current

    fun checkNotifGranted() = Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
        ContextCompat.checkSelfPermission(
            context, Manifest.permission.POST_NOTIFICATIONS,
        ) == PackageManager.PERMISSION_GRANTED

    val pm = context.getSystemService(Context.POWER_SERVICE) as? PowerManager
    fun checkBatteryIgnored() = pm?.isIgnoringBatteryOptimizations(context.packageName) == true

    var notifGranted by remember { mutableStateOf(checkNotifGranted()) }
    var batteryIgnored by remember { mutableStateOf(checkBatteryIgnored()) }

    // startActivity() es async: el diálogo/ajuste del sistema todavía no se
    // mostró cuando la corrutina del onClick sigue — sin esto el "✓
    // permitido" nunca reflejaba lo que el usuario realmente eligió hasta
    // salir y reentrar a Ajustes.
    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                notifGranted = checkNotifGranted()
                batteryIgnored = checkBatteryIgnored()
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    PandaCard(title = "PERMISOS") {
        PermissionRow(
            label = "Mostrar notificaciones",
            granted = notifGranted,
            onRequest = {
                val intent = Intent(AndroidSettings.ACTION_APP_NOTIFICATION_SETTINGS)
                    .putExtra(AndroidSettings.EXTRA_APP_PACKAGE, context.packageName)
                context.startActivity(intent)
            },
        )
        Spacer(Modifier.height(8.dp))
        PermissionRow(
            label = "Funcionar sin ahorro de batería",
            granted = batteryIgnored,
            onRequest = {
                @SuppressLint("BatteryLife")
                val intent = Intent(
                    AndroidSettings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
                    Uri.fromParts("package", context.packageName, null),
                ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                try {
                    context.startActivity(intent)
                } catch (_: Exception) {
                    val fallback = Intent(
                        AndroidSettings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS,
                    ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    context.startActivity(fallback)
                }
            },
        )
        Spacer(Modifier.height(8.dp))
        OutlinedButton(
            onClick = {
                val intent = Intent(
                    AndroidSettings.ACTION_APPLICATION_DETAILS_SETTINGS,
                    Uri.fromParts("package", context.packageName, null),
                ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                context.startActivity(intent)
            },
            modifier = Modifier.fillMaxWidth(),
        ) {
            Text("Abrir ajustes de la app en Android")
        }
        Text(
            "Si los avisos no llegan con la pantalla apagada, da el permiso de batería de arriba. " +
                "En Honor y Xiaomi además hay que activar a mano \"Inicio automático\" y dejar la batería de la app en \"Sin restricciones\", desde los ajustes del sistema.",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(top = 8.dp),
        )
    }
}

@Composable
private fun PermissionRow(label: String, granted: Boolean, onRequest: () -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(label, style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurface,
            modifier = Modifier.weight(1f))
        if (granted) {
            Text("Permitido",
                style = MaterialTheme.typography.bodyMedium, color = LocalPandaColors.current.green)
        } else {
            OutlinedButton(onClick = onRequest) { Text("Pedir") }
        }
    }
}
