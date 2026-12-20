package io.github.pandaakira.apppanda.data

import io.github.pandaakira.apppanda.data.models.SseEvent
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.channels.ProducerScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.channelFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.shareIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** Pending sudo approval request — vive en memoria, no se persiste.
 *  Guarda el backend del PC que la emitió: la decisión se manda a ESE PC
 *  aunque el perfil activo sea otro. */
data class SudoPending(
    val rid: String,
    val prompt: String,
    val command: String,
    val timeoutS: Int,
    val receivedAtMs: Long,
    val profileId: String,
    val pcName: String,
    val baseUrl: String,
    val token: String,
) {
    /** Identifica la solicitud entre todos los PCs (el rid es solo por PC). */
    val key: String get() = "$profileId/$rid"
}

/** Evento SSE junto con el PC que lo emitió. */
data class ProfileEvent(val profile: Profile, val evt: SseEvent)

/** Tipos de evento del Enlace, que llegan de TODOS los PCs (no solo del
 *  activo). "hello" avisa que un PC se (re)conectó: el celu le reenvía su
 *  estado (batería, red) porque el daemon pudo haberse reiniciado. */
val ENLACE_TIPOS = setOf("hello", "aviso", "portapapeles", "archivo", "sonar", "media_estado", DESCONECTADO)

/** Evento sintético: se cayó el SSE de un PC (sus reproductores ya no valen). */
const val DESCONECTADO = "__desconectado__"

/** Singleton liviano que mantiene el API del PC activo y los streams SSE de
 *  todos los PCs configurados. */
class PandaRepository(
    private val settings: Settings,
    private val scope: CoroutineScope,
) {
    private val _api = MutableStateFlow<PandaApi?>(null)
    val api: StateFlow<PandaApi?> = _api.asStateFlow()

    /** Id del perfil activo ("" en una instalación legacy sin perfiles). */
    private val _activeProfileId = MutableStateFlow<String?>(null)

    /** Timestamp (epoch ms) del último evento SSE recibido del PC activo.
     *  Permite a la UI mostrar "conectado" si fue hace menos de N segundos. */
    private val _lastEventAt = MutableStateFlow<Long>(0)
    val lastEventAt: StateFlow<Long> = _lastEventAt.asStateFlow()

    /** Última vez que se leyó CUALQUIER línea del stream SSE del PC activo
     *  (incluido heartbeat). Si esto avanza pero lastEventAt queda, el parser
     *  falla. */
    private val _lastByteAt = MutableStateFlow<Long>(0)
    val lastByteAt: StateFlow<Long> = _lastByteAt.asStateFlow()

    /** Últimas métricas en vivo del PC activo. Se guardan aquí (y no en la
     *  pantalla) para que Inicio las muestre al instante al volver de otra
     *  pestaña, en vez de quedar en blanco hasta el próximo tick. */
    private val _lastMetrics = MutableStateFlow<SseEvent?>(null)
    val lastMetrics: StateFlow<SseEvent?> = _lastMetrics.asStateFlow()

    /** Actividad reciente del PC activo (arranques, servicios caídos,
     *  sesiones…), la más nueva primero. Sobrevive al cambio de pestaña. */
    private val _recentEvents = MutableStateFlow<List<SseEvent>>(emptyList())
    val recentEvents: StateFlow<List<SseEvent>> = _recentEvents.asStateFlow()

    private val _lastError = MutableStateFlow<String?>(null)
    val lastError: StateFlow<String?> = _lastError.asStateFlow()

    private val _parseErrorCount = MutableStateFlow(0)
    val parseErrorCount: StateFlow<Int> = _parseErrorCount.asStateFlow()

    /** Solicitudes de sudo pendientes de CUALQUIER PC, en orden de llegada.
     *  La UI muestra un dialog modal para la primera. AlertsService las
     *  agrega cuando llega un sudo_request; el dialog las quita al decidir o
     *  al vencer el timeout. Es una cola para que dos PCs pidiendo a la vez
     *  no se pisen. */
    private val _pendingSudo = MutableStateFlow<List<SudoPending>>(emptyList())
    val pendingSudo: StateFlow<List<SudoPending>> = _pendingSudo.asStateFlow()

    /** Encola la solicitud. Devuelve false si ya estaba: el backend reenvía
     *  las pendientes cada vez que el SSE se reconecta. */
    fun addPendingSudo(req: SudoPending): Boolean {
        var added = false
        _pendingSudo.update { list ->
            added = list.none { it.key == req.key }
            if (added) list + req else list
        }
        return added
    }

    fun clearPendingSudo(key: String) {
        _pendingSudo.update { list -> list.filterNot { it.key == key } }
    }

    /** PCs a escuchar. Sin perfiles (instalación legacy aún sin migrar) cae
     *  al backend suelto como un PC con id "", el mismo que devuelve
     *  Settings.activeProfileId en ese caso. */
    /** Los PCs configurados (lo que escucha el SSE), para el Enlace. */
    val perfilesEnlace: Flow<List<Profile>> get() = watchedProfiles

    private val watchedProfiles: Flow<List<Profile>> =
        combine(settings.profiles, settings.config) { profiles, cfg ->
            when {
                profiles.isNotEmpty() -> profiles.filter { it.isConfigured }
                cfg.isConfigured -> listOf(Profile("", "PC", cfg.baseUrl, cfg.token))
                else -> emptyList()
            }
        }.distinctUntilChanged { a, b ->
            // La MAC de encendido no afecta al SSE: guardarla no reconecta.
            a.map { it.copy(wolMac = "") } == b.map { it.copy(wolMac = "") }
        }

    /** Source flow: una conexión SSE por PC, compartida entre todos los
     *  colectores (HomeScreen + AlertsService). Si nadie escucha por 5s, las
     *  conexiones se cierran; cuando alguien vuelve a escuchar, se reabren.
     *
     *  Antes solo había conexión con el PC activo, así que las solicitudes
     *  sudo de los otros PCs no llegaban hasta cambiar de perfil. Ahora se
     *  escuchan todos a la vez y cambiar de perfil no reconecta nada: solo
     *  cambia qué eventos pasan por [events]. */
    @OptIn(ExperimentalCoroutinesApi::class)
    private val allEvents: SharedFlow<ProfileEvent> = watchedProfiles.flatMapLatest { profiles ->
        if (profiles.isEmpty()) {
            emptyFlow()
        } else channelFlow {
            for (p in profiles) launch { streamProfile(p) }
        }
    }.shareIn(
        scope = scope,
        started = SharingStarted.WhileSubscribed(stopTimeoutMillis = 5_000),
        replay = 0,
    )

    /** Eventos del PC activo (métricas en vivo, alertas, servicios…). */
    val events: Flow<SseEvent> = allEvents
        .filter { it.profile.id == _activeProfileId.value && it.evt.type !in ENLACE_TIPOS }
        .map { it.evt }

    /** Eventos del Enlace de TODOS los PCs. */
    val enlaceEvents: Flow<ProfileEvent> = allEvents
        .filter { it.evt.type in ENLACE_TIPOS }

    /** Solicitudes sudo de TODOS los PCs, sin importar cuál está activo. */
    val sudoRequests: Flow<SudoPending> = allEvents
        .filter { it.evt.type == "sudo_request" && !it.evt.rid.isNullOrBlank() }
        .map { (p, evt) ->
            SudoPending(
                rid = evt.rid.orEmpty(),
                prompt = evt.prompt.orEmpty(),
                command = evt.command.orEmpty(),
                timeoutS = evt.timeoutS ?: 60,
                receivedAtMs = System.currentTimeMillis(),
                profileId = p.id,
                pcName = p.name.ifBlank { evt.hostname ?: "PC" },
                baseUrl = p.baseUrl,
                token = p.token,
            )
        }

    private val wakeMacLearned = mutableSetOf<String>()

    /** Guarda en el perfil la MAC cableada del PC mientras está encendido, para
     *  poder encenderlo después con Wake-on-LAN sin configurar nada. Una vez por
     *  perfil y sesión de la app; no pisa una MAC escrita a mano. */
    private fun learnWakeMac(profileId: String, api: PandaApi) {
        if (profileId.isBlank() || !synchronized(wakeMacLearned) { wakeMacLearned.add(profileId) }) return
        scope.launch(Dispatchers.IO) {
            val current = settings.profiles.first().firstOrNull { it.id == profileId } ?: return@launch
            if (current.wolMac.isNotBlank()) return@launch
            val info = runCatching { api.wolInfo() }.getOrNull() ?: return@launch
            val mac = info.interfaces.firstOrNull()?.mac?.takeIf { WakeOnLan.isValidMac(it) } ?: return@launch
            val latest = settings.profiles.first().firstOrNull { it.id == profileId } ?: return@launch
            if (latest.wolMac.isBlank()) settings.upsertProfile(latest.copy(wolMac = mac))
        }
    }

    /** Mantiene abierto el SSE de un PC, reconectando con backoff. Solo el
     *  PC activo actualiza el estado de conexión que muestra la UI. */
    private suspend fun ProducerScope<ProfileEvent>.streamProfile(p: Profile) {
        val api = PandaApi(p.baseUrl, p.token)
        var backoffMs = 1_000L
        fun isActiveProfile() = p.id == _activeProfileId.value
        try {
            while (true) {
                try {
                    api.events(onByte = {
                        if (isActiveProfile()) _lastByteAt.value = System.currentTimeMillis()
                    }).collect { evt ->
                        if (evt.type == "__parse_error__") {
                            if (isActiveProfile()) {
                                _parseErrorCount.value = _parseErrorCount.value + 1
                                _lastError.value = "parse: ${evt.title}"
                            }
                            return@collect
                        }
                        backoffMs = 1_000
                        if (isActiveProfile()) {
                            val now = System.currentTimeMillis()
                            _lastEventAt.value = now
                            _lastError.value = null
                            when {
                                evt.type == "metric_tick" -> _lastMetrics.value = evt
                                evt.type !in ENLACE_TIPOS && evt.type != "sudo_request" -> {
                                    val stamped = if (evt.ts > 0) evt else evt.copy(ts = now / 1000)
                                    _recentEvents.value = (listOf(stamped) + _recentEvents.value).take(30)
                                }
                            }
                        }
                        if (evt.type == "hello") learnWakeMac(p.id, api)
                        send(ProfileEvent(p, evt))
                    }
                } catch (e: CancellationException) {
                    // Cambió la lista de PCs o se cerró el flow: propagar, no tragar.
                    throw e
                } catch (e: Exception) {
                    if (isActiveProfile()) {
                        _lastError.value = "conn: ${e.message?.take(80) ?: e::class.simpleName}"
                    }
                }
                trySend(ProfileEvent(p, SseEvent(type = DESCONECTADO)))
                delay(backoffMs)
                backoffMs = (backoffMs * 2).coerceAtMost(30_000)
            }
        } finally {
            api.close()
        }
    }

    // Init al final: las propiedades de arriba ya están inicializadas cuando
    // arrancan los colectores.
    init {
        scope.launch(Dispatchers.IO) {
            // distinctUntilChanged: reconstruir el API solo cuando cambia el
            // backend (baseUrl/token), no ante cada escritura de settings (tema,
            // push, etc.). Cambiar de perfil a otro PC sí lo dispara.
            settings.config.distinctUntilChanged().collect { cfg ->
                _api.value?.close()
                _api.value = if (cfg.isConfigured) PandaApi(cfg.baseUrl, cfg.token) else null
            }
        }
        scope.launch {
            settings.activeProfileId.distinctUntilChanged().collect { id ->
                _activeProfileId.value = id
                // El estado de conexión es del PC activo: al cambiar, empieza
                // de cero hasta que llegue el primer evento del nuevo.
                _lastEventAt.value = 0
                _lastByteAt.value = 0
                _lastError.value = null
                _lastMetrics.value = null
                _recentEvents.value = emptyList()
            }
        }
    }
}
