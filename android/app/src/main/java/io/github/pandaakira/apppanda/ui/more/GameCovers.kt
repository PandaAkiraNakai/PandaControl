package io.github.pandaakira.apppanda.ui.more

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.LruCache
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.remember
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import io.github.pandaakira.apppanda.data.PandaApi
import io.github.pandaakira.apppanda.data.models.Game
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import kotlinx.coroutines.withContext
import java.io.File

// ─── Carátulas de juegos ─────────────────────────────────────────────────────

/** Una carátula guardada sirve una semana antes de volver a pedirla al PC. */
private const val COVER_MAX_AGE_MS = 7L * 24 * 60 * 60 * 1000

/** Ancho al que se decodifican: alcanza para una baldosa de la grilla. Las
 *  originales miden 600×900; enteras ocuparían cuatro veces más memoria. */
private const val COVER_WIDTH_PX = 300

/** Descargas simultáneas: suficiente para llenar la pantalla rápido sin
 *  saturar la conexión por Tailscale. */
private const val COVER_PARALLEL = 3

/** Carátulas ya decodificadas, para no rehacerlas al volver a la pantalla. */
private val memory = LruCache<String, ImageBitmap>(64)

/**
 * Carátulas de [games], por appid. Se van llenando a medida que llegan: primero
 * de la memoria, después del disco del celular y recién entonces del PC, así
 * la segunda vez la grilla aparece completa y sin gastar datos.
 */
@Composable
internal fun rememberGameCovers(api: PandaApi?, games: List<Game>?): Map<String, ImageBitmap> {
    val context = LocalContext.current.applicationContext
    val covers = remember { mutableStateMapOf<String, ImageBitmap>() }
    LaunchedEffect(api, games) {
        val current = api ?: return@LaunchedEffect
        val limit = Semaphore(COVER_PARALLEL)
        games.orEmpty().filter { it.cover && it.appid !in covers }.forEach { g ->
            launch {
                limit.withPermit {
                    loadCover(context, current, g.appid)?.let { covers[g.appid] = it }
                }
            }
        }
    }
    return covers
}

private suspend fun loadCover(context: Context, api: PandaApi, appid: String): ImageBitmap? =
    withContext(Dispatchers.IO) {
        // El appid es numérico; se filtra igual porque termina en un nombre de archivo.
        val key = appid.filter { it.isDigit() }
        if (key.isEmpty()) return@withContext null
        memory.get(key)?.let { return@withContext it }

        val dir = File(context.cacheDir, "caratulas").apply { mkdirs() }
        val file = File(dir, key)
        val fresh = file.isFile &&
            System.currentTimeMillis() - file.lastModified() < COVER_MAX_AGE_MS

        var bitmap = if (fresh) decode(file) else null
        if (bitmap == null) {
            val bytes = runCatching { api.gameCover(key) }.getOrNull()
            if (bytes != null) {
                runCatching { file.writeBytes(bytes) }
                bitmap = decode(file)
            }
        }
        // Sin conexión, una carátula vieja es mejor que ninguna.
        if (bitmap == null && file.isFile) bitmap = decode(file)

        bitmap?.asImageBitmap()?.also { memory.put(key, it) }
    }

/** Decodifica reducida al ancho de la baldosa y sin canal alfa (las carátulas
 *  son opacas): cada una ocupa unos 270 KB en vez de más de 2 MB. */
private fun decode(file: File): Bitmap? = runCatching {
    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeFile(file.path, bounds)
    if (bounds.outWidth <= 0) return@runCatching null
    var sample = 1
    while (bounds.outWidth / (sample * 2) >= COVER_WIDTH_PX) sample *= 2
    BitmapFactory.decodeFile(
        file.path,
        BitmapFactory.Options().apply {
            inSampleSize = sample
            inPreferredConfig = Bitmap.Config.RGB_565
        },
    )
}.getOrNull()
