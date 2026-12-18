package io.github.pandaakira.apppanda.enlace

import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.PandaApi
import io.github.pandaakira.apppanda.data.Profile
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import java.util.concurrent.ConcurrentHashMap

/**
 * Enlace: lo que antes hacía KDE Connect, sobre la misma conexión de Panda
 * Control. El celu es el centro: manda a TODOS los PCs configurados (torre,
 * laptop...) y reenvía entre ellos el portapapeles.
 */
class EnlaceHub(private val app: PandaApp) {

    /** Un cliente por PC, reutilizado (crear PandaApi arma dos HttpClient). */
    private val apis = ConcurrentHashMap<String, PandaApi>()

    val scope: CoroutineScope get() = app.appScope

    /** Último texto que llegó de un PC al portapapeles del celu: cuando el
     *  vigía lo detecta como "copia nueva" no se devuelve. */
    @Volatile var ultimoClipRemoto: String? = null

    /** Último texto que el celu mandó a los PCs (evita mandar lo mismo dos veces). */
    @Volatile var ultimoClipEnviado: String? = null

    suspend fun perfiles(): List<Profile> = app.repository.perfilesEnlace.first()

    @Synchronized
    fun api(p: Profile): PandaApi {
        val k = "${p.id}|${p.baseUrl}|${p.token}"
        return apis.getOrPut(k) {
            // Si el perfil cambió de URL o token, cerrar el cliente viejo.
            apis.keys.filter { it.startsWith("${p.id}|") && it != k }.forEach { old ->
                apis.remove(old)?.close()
            }
            PandaApi(p.baseUrl, p.token)
        }
    }

    /** Corre [block] contra cada PC en paralelo (menos [excepto]); los que no
     *  responden en 20 s o fallan se ignoran. Devuelve cuántos respondieron bien. */
    suspend fun aTodos(
        excepto: String? = null,
        block: suspend (Profile, PandaApi) -> Boolean,
    ): Int {
        val lista = perfiles().filter { it.id != excepto }
        var ok = 0
        coroutineScope {
            lista.forEach { p ->
                launch(Dispatchers.IO) {
                    val r = withTimeoutOrNull(20_000) {
                        runCatching { block(p, api(p)) }.getOrDefault(false)
                    }
                    if (r == true) synchronized(this@EnlaceHub) { ok++ }
                }
            }
        }
        return ok
    }

    /** Lanza [aTodos] sin esperar. */
    fun aTodosAsync(excepto: String? = null, block: suspend (Profile, PandaApi) -> Boolean) {
        scope.launch(Dispatchers.IO) { aTodos(excepto, block) }
    }

    /** Manda un texto del celu a los PCs (si no es eco de lo que llegó de uno). */
    fun mandarPortapapeles(texto: String, forzar: Boolean = false) {
        if (texto.isBlank() || texto.length > 1_000_000) return
        if (!forzar && (texto == ultimoClipRemoto || texto == ultimoClipEnviado)) return
        ultimoClipEnviado = texto
        aTodosAsync { _, api -> api.enlacePortapapeles(texto) }
    }
}
