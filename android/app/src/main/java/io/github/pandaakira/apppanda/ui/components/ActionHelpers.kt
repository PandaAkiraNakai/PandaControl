package io.github.pandaakira.apppanda.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.SnackbarData
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SnackbarVisuals
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors
import io.github.pandaakira.apppanda.ui.theme.LocalPandaShapes
import io.github.pandaakira.apppanda.ui.theme.PandaIcons
import kotlinx.coroutines.Job
import kotlinx.coroutines.withTimeoutOrNull
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.getValue
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.repeatOnLifecycle
import io.github.pandaakira.apppanda.data.PandaApi
import io.github.pandaakira.apppanda.data.models.ActionResult
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * Fetchea [fetch] apenas hay [api] disponible y cada [intervalMs] mientras
 * el composable siga en pantalla, reintentando solo ante un error
 * transitorio (red, Doze) en vez de quedar pegado al primer fallo — que es
 * el bug que tenían todas las pantallas antes de este helper: un solo
 * intento en LaunchedEffect(api) que, si fallaba una vez, no se volvía a
 * disparar hasta que la pantalla se recreaba (cambiar de tab y volver).
 * [key] fuerza un refetch inmediato (cambiar de filtro, un botón
 * "Refrescar", etc.) sin esperar al próximo tick.
 *
 * Solo sondea con la app visible (STARTED): en segundo plano se pausa, para
 * no gastar batería ni datos por Tailscale, y al volver pide al tiro.
 */
@Composable
fun <T> PollingEffect(
    api: PandaApi?,
    key: Any? = Unit,
    intervalMs: Long = 10_000,
    onResult: (T) -> Unit,
    onError: (String?) -> Unit,
    fetch: suspend (PandaApi) -> T,
) {
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(api, key, lifecycle) {
        val current = api ?: return@LaunchedEffect
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                try {
                    onResult(withContext(Dispatchers.IO) { fetch(current) })
                    onError(null)
                } catch (e: CancellationException) {
                    throw e  // pausa o salida de pantalla, no un error de red
                } catch (e: Exception) {
                    onError(e.message ?: e::class.simpleName)
                }
                delay(intervalMs)
            }
        }
    }
}

/** Llama [onTick] cada [intervalMs] mientras la app esté visible (STARTED). */
@Composable
fun TickerEffect(key: Any?, intervalMs: Long, onTick: () -> Unit) {
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(key, lifecycle) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                delay(intervalMs)
                onTick()
            }
        }
    }
}

@Composable
fun ConfirmDialog(
    title: String,
    message: String,
    confirmLabel: String = "Sí",
    cancelLabel: String = "Cancelar",
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = {
            Text(
                title,
                style = MaterialTheme.typography.titleLarge,
                color = MaterialTheme.colorScheme.onSurface,
            )
        },
        text = {
            Text(
                message,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        },
        confirmButton = {
            TextButton(onClick = { onConfirm() }) {
                Text(confirmLabel, color = MaterialTheme.colorScheme.error)
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text(cancelLabel) }
        },
        containerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
    )
}

/**
 * Avisos breves con el resultado de una acción (se abrió la app, falló el
 * reinicio…). Los dibuja AppNav sobre la barra de navegación, así se ven
 * aunque la pantalla esté desplazada: antes el resultado salía en una tarjeta
 * al final de la lista y había que bajar a buscarlo.
 */
class Feedback(private val host: SnackbarHostState, private val scope: CoroutineScope) {
    private var job: Job? = null

    fun show(message: String, ok: Boolean) {
        // Un aviso nuevo reemplaza al anterior en vez de hacer cola.
        job?.cancel()
        job = scope.launch {
            withTimeoutOrNull(if (ok) 2_200L else 7_000L) {
                host.showSnackbar(FeedbackVisuals(message, ok))
            }
        }
    }
}

class FeedbackVisuals(override val message: String, val ok: Boolean) : SnackbarVisuals {
    override val actionLabel: String? = null
    override val withDismissAction: Boolean = false
    override val duration: SnackbarDuration = SnackbarDuration.Indefinite
}

/** Canal de avisos de la app; `null` fuera de AppNav (vistas previas, diálogos). */
val LocalFeedback = staticCompositionLocalOf<Feedback?> { null }

/** Aviso con el color del resultado: verde si salió bien, rojo si falló. */
@Composable
fun FeedbackSnackbar(data: SnackbarData) {
    val ok = (data.visuals as? FeedbackVisuals)?.ok ?: true
    val color = if (ok) LocalPandaColors.current.green else MaterialTheme.colorScheme.error
    val shape = RoundedCornerShape(LocalPandaShapes.current.cornerSmall.coerceAtLeast(8.dp))
    Row(
        Modifier
            .padding(horizontal = 16.dp, vertical = 8.dp)
            .fillMaxWidth()
            .clip(shape)
            .background(MaterialTheme.colorScheme.surfaceContainerHigh)
            .border(1.dp, color.copy(alpha = 0.60f), shape)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            if (ok) PandaIcons.checkCircle else PandaIcons.errorOutline,
            contentDescription = if (ok) "Listo" else "Error",
            tint = color,
            modifier = Modifier.size(20.dp),
        )
        Spacer(Modifier.width(10.dp))
        Text(
            data.visuals.message,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurface,
            maxLines = 4,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/**
 * Ejecuta acciones contra el PC y publica su resultado. Mientras corre una,
 * [busy] deshabilita los controles de la pantalla; al terminar avisa por
 * [Feedback]. Los errores se avisan siempre; con `quiet = true` el éxito no
 * (controles que se tocan seguido, como el volumen, donde el cambio ya se ve).
 */
class ActionExecutor(
    private val scope: CoroutineScope,
    private val getApi: () -> PandaApi?,
    private val feedback: Feedback? = null,
) {
    var status by mutableStateOf<String?>(null)
        private set
    var ok by mutableStateOf<Boolean?>(null)
        private set
    var busy by mutableStateOf(false)
        private set

    fun run(label: String, quiet: Boolean = false, block: suspend (PandaApi) -> ActionResult) {
        val api = getApi() ?: run {
            finish("Falta configurar la conexión con el PC", false, quiet = false)
            return
        }
        busy = true
        status = "$label…"
        ok = null
        scope.launch {
            try {
                val r = withContext(Dispatchers.IO) { block(api) }
                if (r.ok) {
                    finish("$label · listo", true, quiet)
                } else {
                    val why = r.result.ifBlank { r.error.orEmpty() }
                    finish("$label · ${friendlyError(why) ?: why.ifBlank { "no se pudo" }}".take(180), false, quiet)
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                val raw = e.message ?: e::class.simpleName.orEmpty()
                finish("$label · ${friendlyError(raw) ?: raw}".take(180), false, quiet)
            } finally {
                busy = false
            }
        }
    }

    private fun finish(message: String, success: Boolean, quiet: Boolean) {
        ok = success
        status = message
        if (!success || !quiet) feedback?.show(message, success)
    }

    fun clear() {
        status = null; ok = null
    }
}

@Composable
fun rememberActionExecutor(getApi: () -> PandaApi?): ActionExecutor {
    val scope = rememberCoroutineScope()
    val feedback = LocalFeedback.current
    return remember(feedback) { ActionExecutor(scope, getApi, feedback) }
}

/**
 * Resultado de la última acción. Dentro de la app lo muestra [Feedback] como
 * aviso flotante, así que aquí no se dibuja nada; la tarjeta queda solo como
 * respaldo donde no hay canal de avisos.
 */
@Composable
fun ActionResultBanner(executor: ActionExecutor) {
    if (LocalFeedback.current != null) return
    val msg = executor.status ?: return
    val color = when (executor.ok) {
        true -> LocalPandaColors.current.green
        false -> MaterialTheme.colorScheme.error
        else -> MaterialTheme.colorScheme.onSurfaceVariant
    }
    PandaCard(
        title = when (executor.ok) {
            true -> "LISTO"
            false -> "ERROR"
            else -> "EN CURSO"
        },
        accent = color,
        highlight = executor.ok == false,
    ) {
        Text(msg, color = color, style = MaterialTheme.typography.bodyMedium)
    }
}
