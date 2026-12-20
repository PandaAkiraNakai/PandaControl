package io.github.pandaakira.apppanda.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.PandaApi
import io.github.pandaakira.apppanda.ui.theme.PandaIcons

/**
 * Lista que se alimenta de una consulta periódica al PC. Resuelve los cuatro
 * estados de toda pantalla de datos: sin PC configurado, cargando (esqueleto),
 * error (con los últimos datos buenos debajo, si los hay) y contenido.
 * [header] va siempre arriba; las pantallas solo aportan `fetch` y `content`.
 * Cambiar [refreshKey] descarta lo mostrado (otro filtro, otros datos);
 * cambiar [reloadKey] solo vuelve a consultar, sin parpadeo.
 */
@Composable
fun <T : Any> PolledList(
    app: PandaApp,
    refreshKey: Any? = Unit,
    reloadKey: Any? = Unit,
    intervalMs: Long = 10_000,
    skeletons: Int = 2,
    header: (LazyListScope.() -> Unit)? = null,
    fetch: suspend (PandaApi) -> T,
    content: LazyListScope.(T) -> Unit,
) {
    val api by app.repository.api.collectAsState()
    var data by remember(api, refreshKey) { mutableStateOf<T?>(null) }
    var error by remember(api, refreshKey) { mutableStateOf<String?>(null) }

    PollingEffect(
        api = api, key = refreshKey to reloadKey, intervalMs = intervalMs,
        onResult = { data = it }, onError = { error = it }, fetch = fetch,
    )

    LazyColumn(
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        modifier = Modifier.fillMaxSize(),
    ) {
        header?.invoke(this)
        val current = data
        when {
            api == null -> item {
                EmptyState(
                    "Conecta un PC en Sistema, Ajustes para ver sus datos.",
                    icon = PandaIcons.computer,
                )
            }
            else -> {
                error?.let { msg -> item(key = "error") { ErrorCard(msg) } }
                if (current != null) {
                    content(current)
                } else if (error == null) {
                    items(skeletons) { LoadingCard() }
                }
            }
        }
    }
}

/** [PolledList] con título de pantalla. */
@Composable
fun <T : Any> RemoteScreen(
    app: PandaApp,
    title: String,
    subtitle: String? = null,
    refreshKey: Any? = Unit,
    fetch: suspend (PandaApi) -> T,
    content: LazyListScope.(T) -> Unit,
) = PolledList(
    app = app,
    refreshKey = refreshKey,
    header = { item(key = "titulo") { ScreenHeader(title, subtitle) } },
    fetch = fetch,
    content = content,
)
