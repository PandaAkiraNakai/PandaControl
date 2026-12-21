package io.github.pandaakira.apppanda.ui.stream

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.models.StreamApp
import io.github.pandaakira.apppanda.data.models.StreamEstado
import io.github.pandaakira.apppanda.ui.components.EmptyState
import io.github.pandaakira.apppanda.ui.components.ErrorCard
import io.github.pandaakira.apppanda.ui.components.IconBadge
import io.github.pandaakira.apppanda.ui.components.LoadingCard
import io.github.pandaakira.apppanda.ui.components.LocalFeedback
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.PollingEffect
import io.github.pandaakira.apppanda.ui.components.ScreenHeader
import io.github.pandaakira.apppanda.ui.components.pandaSurface
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import io.github.pandaakira.apppanda.ui.theme.PandaIcons
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * Moonlight para Android: se abre directo en un PC y una app con su
 * ShortcutTrampoline (exportado), igual que sus accesos directos.
 * Se pasa el AppId que calcula el backend y no solo el nombre: con el nombre,
 * Moonlight busca en su caché de apps y, si está vieja, abre otra app.
 */
object Moonlight {
    const val PKG = "com.limelight"

    fun instalado(ctx: Context): Boolean =
        runCatching { ctx.packageManager.getPackageInfo(PKG, 0) }.isSuccess

    /** Devuelve null si abrió Moonlight, o el motivo si no pudo. */
    fun abrir(ctx: Context, uuid: String, app: StreamApp): String? {
        val i = Intent()
            .setClassName(PKG, "$PKG.ShortcutTrampoline")
            .putExtra("UUID", uuid)
            .putExtra("AppName", app.nombre)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        if (app.id.isNotBlank()) i.putExtra("AppId", app.id)
        return try {
            ctx.startActivity(i); null
        } catch (e: ActivityNotFoundException) {
            "Moonlight no está instalado"
        } catch (e: SecurityException) {
            "Moonlight no dejó abrirse: ${e.message}"
        }
    }

    /**
     * Panda Control se muestra sobre la pantalla de bloqueo (para aprobar sudo),
     * pero Moonlight no: abierto con el celu bloqueado, su trampolín se cierra
     * solo al instante. Si hay bloqueo, primero se pide desbloquear (huella o
     * PIN) y recién entonces se abre Moonlight.
     */
    fun abrirTrasDesbloquear(ctx: Context, uuid: String, app: StreamApp, onError: (String) -> Unit) {
        val km = ctx.getSystemService(Context.KEYGUARD_SERVICE) as android.app.KeyguardManager
        val act = ctx.findActivity()
        if (!km.isKeyguardLocked || act == null) {
            abrir(ctx, uuid, app)?.let(onError)
            return
        }
        km.requestDismissKeyguard(act, object : android.app.KeyguardManager.KeyguardDismissCallback() {
            override fun onDismissSucceeded() {
                abrir(ctx, uuid, app)?.let(onError)
            }
            override fun onDismissCancelled() = onError("Desbloquea el celular para abrir Moonlight")
            override fun onDismissError() = onError("No se pudo quitar el bloqueo del celular")
        })
    }

    private fun Context.findActivity(): android.app.Activity? {
        var c: Context? = this
        while (c is android.content.ContextWrapper) {
            if (c is android.app.Activity) return c
            c = c.baseContext
        }
        return null
    }

    fun abrirTienda(ctx: Context) {
        val market = Intent(Intent.ACTION_VIEW, Uri.parse("market://details?id=$PKG"))
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        runCatching { ctx.startActivity(market) }.onFailure {
            ctx.startActivity(
                Intent(Intent.ACTION_VIEW, Uri.parse("https://play.google.com/store/apps/details?id=$PKG"))
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            )
        }
    }
}

/**
 * Transmitir: deja el PC listo (sesión desbloqueada y Sunshine arriba) y abre
 * Moonlight directo en la app elegida, sin pasos a mano.
 */
@Composable
fun StreamScreen(app: PandaApp) {
    val api by app.repository.api.collectAsState()
    val ctx = LocalContext.current
    val feedback = LocalFeedback.current
    val scope = rememberCoroutineScope()
    var estado by remember { mutableStateOf<StreamEstado?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var preparando by remember { mutableStateOf<String?>(null) }
    val moonlight = remember { Moonlight.instalado(ctx) }

    PollingEffect(
        api = api, intervalMs = 15_000,
        onResult = { estado = it }, onError = { error = it },
    ) { it.streamEstado() }

    fun transmitir(a: StreamApp) {
        val current = api ?: return
        preparando = a.nombre
        scope.launch {
            try {
                val r = withContext(Dispatchers.IO) { current.streamPreparar() }
                estado = r
                val fallo = when {
                    r.error != null -> r.error
                    r.result != "ok" -> r.result ?: "el PC no respondió"
                    r.uniqueid.isBlank() -> "el PC no dio su identidad de Sunshine"
                    else -> null
                }
                if (fallo != null) {
                    feedback?.show("Transmitir · $fallo", false)
                } else {
                    Moonlight.abrirTrasDesbloquear(ctx, r.uniqueid, a) { feedback?.show(it, false) }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                feedback?.show("Transmitir · ${e.message ?: e::class.simpleName}", false)
            } finally {
                preparando = null
            }
        }
    }

    val c = LocalPandaColors.current
    LazyColumn(
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
        modifier = Modifier.fillMaxSize(),
    ) {
        item { ScreenHeader("Transmitir", "Ve y controla el PC desde el celular con Moonlight") }
        val e = estado
        when {
            api == null -> item { EmptyState("Conecta un PC en Sistema, Ajustes.") }
            error != null && e == null -> item { ErrorCard(error!!) }
            e == null -> item { LoadingCard() }
            !e.instalado -> item {
                EmptyState(
                    "Este PC no tiene Sunshine, el servidor que transmite la pantalla.",
                    icon = PandaIcons.desktopWindows,
                )
            }
            else -> {
                item { EstadoCard(e, moonlight) }
                if (!moonlight) {
                    item {
                        PandaCard("FALTA MOONLIGHT", accent = c.orange, highlight = true) {
                            Text(
                                "Moonlight es la app que muestra la pantalla del PC en el celular.",
                                style = MaterialTheme.typography.bodyMedium,
                            )
                            Spacer(Modifier.padding(4.dp))
                            Button(onClick = { Moonlight.abrirTienda(ctx) }) { Text("Instalar Moonlight") }
                        }
                    }
                }
                if (e.apps.isEmpty()) {
                    item { EmptyState("Sunshine no tiene apps configuradas.") }
                }
                items(e.apps, key = { it.id.ifBlank { it.nombre } }) { a ->
                    AppRow(
                        a,
                        cargando = preparando == a.nombre,
                        enabled = moonlight && preparando == null,
                        tint = if (a.nombre.contains("Steam")) c.orange else c.cyan,
                    ) { transmitir(a) }
                }
                item {
                    Text(
                        "Al tocar una, el PC desbloquea la sesión y enciende Sunshine si hace falta; " +
                            "luego se abre Moonlight. Para salir, en Moonlight: atrás y \"Salir\".",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(horizontal = 4.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun EstadoCard(e: StreamEstado, moonlight: Boolean) {
    val c = LocalPandaColors.current
    val listo = e.activo && e.sesion == "unlocked" && moonlight
    PandaCard(
        if (listo) "LISTO PARA TRANSMITIR" else "SE PREPARA AL TOCAR",
        accent = if (listo) c.green else c.yellow,
    ) {
        Linea("PC", e.host.ifBlank { "—" }, MaterialTheme.colorScheme.onSurface)
        Linea(
            "Sesión",
            when (e.sesion) {
                "unlocked" -> "desbloqueada"
                "locked" -> "bloqueada (se desbloquea sola)"
                "login" -> "sin iniciar (se inicia sola)"
                else -> "desconocida"
            },
            if (e.sesion == "unlocked") c.green else c.yellow,
        )
        Linea(
            "Sunshine",
            if (e.activo) "encendido" else "apagado (se enciende solo)",
            if (e.activo) c.green else c.yellow,
        )
        Linea(
            "Moonlight",
            if (moonlight) "instalado" else "no instalado",
            if (moonlight) c.green else c.orange,
        )
    }
}

@Composable
private fun Linea(k: String, v: String, color: Color) {
    Row(Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
        Text(
            k, style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.width(96.dp),
        )
        Text(v, style = MaterialTheme.typography.bodyMedium, color = color)
    }
}

@Composable
private fun AppRow(
    a: StreamApp,
    cargando: Boolean,
    enabled: Boolean,
    tint: Color,
    onClick: () -> Unit,
) {
    Row(
        Modifier
            .fillMaxWidth()
            .pandaSurface()
            .clickable(enabled = enabled, onClickLabel = "Transmitir", onClick = onClick)
            .heightIn(min = 64.dp)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        IconBadge(
            if (a.nombre.contains("Steam")) PandaIcons.sportsEsports else PandaIcons.desktopWindows,
            tint,
        )
        Spacer(Modifier.width(14.dp))
        Column(Modifier.weight(1f)) {
            Text(a.nombre, style = MaterialTheme.typography.titleMedium)
            Text(
                if (cargando) "Preparando el PC…" else "Abrir en Moonlight",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (cargando) {
            CircularProgressIndicator(Modifier.size(22.dp), strokeWidth = 2.dp)
        } else {
            androidx.compose.material3.Icon(
                PandaIcons.playArrow, contentDescription = null,
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}
