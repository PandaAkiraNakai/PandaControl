package io.github.pandaakira.apppanda.data.models

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement

@Serializable
data class HealthResponse(val ok: Boolean, val version: String)

@Serializable
data class VersionResponse(
    val version: String,
    val hostname: String,
    val kernel: String,
    @SerialName("boot_id") val bootId: String,
)

@Serializable
data class CpuInfo(val pct: Double, val cores: Int)

@Serializable
data class LoadAvg(
    @SerialName("1m") val m1: Double,
    @SerialName("5m") val m5: Double,
    @SerialName("15m") val m15: Double,
)

@Serializable
data class RamInfo(
    @SerialName("total_g") val totalG: Double,
    @SerialName("used_g") val usedG: Double,
    val pct: Double,
)

@Serializable
data class SystemStatus(
    val hostname: String,
    val kernel: String,
    @SerialName("uptime_s") val uptimeS: Double,
    @SerialName("boot_id") val bootId: String,
    val cpu: CpuInfo,
    val load: LoadAvg,
    val ram: RamInfo,
)

@Serializable
data class DiskMount(
    val source: String,
    val mount: String,
    @SerialName("size_g") val sizeG: Double,
    @SerialName("used_g") val usedG: Double,
    val pct: Double,
)

@Serializable
data class DiskResponse(val mounts: List<DiskMount>)

@Serializable
data class TempEntry(val chip: String, val label: String, val c: Double)

@Serializable
data class TempsResponse(val temps: List<TempEntry>)

@Serializable
data class GpuEntry(
    val name: String,
    val vendor: String,
    val pct: Double? = null,
    @SerialName("mem_pct") val memPct: Double? = null,
    @SerialName("mem_used_g") val memUsedG: Double? = null,
    @SerialName("mem_total_g") val memTotalG: Double? = null,
    @SerialName("temp_c") val tempC: Double? = null,
    @SerialName("power_w") val powerW: Double? = null,
    @SerialName("fan_rpm") val fanRpm: Int? = null,
)

@Serializable
data class GpusResponse(val gpus: List<GpuEntry>)

@Serializable
data class ProcessRow(
    val pid: String,
    val user: String,
    @SerialName("cpu_pct") val cpuPct: String,
    @SerialName("ram_pct") val ramPct: String,
    val comm: String,
)

@Serializable
data class ProcessesResponse(val sort: String, val rows: List<ProcessRow>)

@Serializable
data class ServiceWatchRow(val unit: String, val state: String)

@Serializable
data class ServicesResponse(
    val failed: List<String>,
    val watch: List<ServiceWatchRow>,
    val manageable: List<String> = emptyList(),
)

@Serializable
data class MetricRow(
    val ts: Long,
    @SerialName("cpu_pct") val cpuPct: Double? = null,
    @SerialName("ram_pct") val ramPct: Double? = null,
    @SerialName("gpu_pct") val gpuPct: Double? = null,
    @SerialName("cpu_temp") val cpuTemp: Double? = null,
    @SerialName("gpu_temp") val gpuTemp: Double? = null,
    val load1: Double? = null,
    @SerialName("disk_pct") val diskPct: Double? = null,
)

@Serializable
data class MetricsResponse(
    val range: String,
    @SerialName("range_s") val rangeS: Long,
    val rows: List<MetricRow>,
)

@Serializable
data class NetInterface(
    @SerialName("rx_bps") val rxBps: Double = 0.0,
    @SerialName("tx_bps") val txBps: Double = 0.0,
    @SerialName("rx_total") val rxTotal: Long = 0,
    @SerialName("tx_total") val txTotal: Long = 0,
)

@Serializable
data class PingResult(val host: String, val ok: Boolean, @SerialName("rtt_ms") val rttMs: Double? = null)

@Serializable
data class NetStatus(
    val interfaces: Map<String, NetInterface> = emptyMap(),
    val pings: List<PingResult> = emptyList(),
)

@Serializable
data class LogsResponse(val priority: String, val n: Int, val output: String)

@Serializable
data class UpdatePkg(val name: String, val from: String, val to: String)

@Serializable
data class UpdatesResponse(
    val count: Int,
    val packages: List<UpdatePkg>,
    val raw: String = "",
)

@Serializable
data class AudioSink(
    val name: String,
    val label: String,
    val icon: String,
    val kind: String,
)

@Serializable
data class AudioMaster(
    @SerialName("volume_pct") val volumePct: Int? = null,
    val muted: Boolean? = null,
    val sink: String = "",
    val error: String? = null,
)

@Serializable
data class AudioMic(
    @SerialName("volume_pct") val volumePct: Int? = null,
    val muted: Boolean? = null,
    val source: String = "",
    val error: String? = null,
)

@Serializable
data class AudioApp(
    val id: Int,
    val label: String,
    val media: String = "",
    @SerialName("volume_pct") val volumePct: Int? = null,
    val muted: Boolean = false,
)

@Serializable
data class AudioResponse(
    val sinks: List<AudioSink>,
    val default: String = "",
    val master: AudioMaster? = null,
    val mic: AudioMic? = null,
    val apps: List<AudioApp> = emptyList(),
    val error: String? = null,
)

@Serializable
data class Scene(val name: String, val label: String)

@Serializable
data class ScenesResponse(val scenes: List<Scene> = emptyList())

@Serializable
data class RunningGame(val appid: String, val name: String)

@Serializable
data class RunningGameResponse(val running: RunningGame? = null)

@Serializable
data class InhibitResponse(val active: Boolean = false)

/** Caffeine (inhibidor de idle). `remainingS` = null → sin temporizador. */
@Serializable
data class CaffeineResponse(
    val active: Boolean = false,
    val backend: String = "",
    val until: Long? = null,
    @SerialName("remaining_s") val remainingS: Long? = null,
)

@Serializable
data class CaffeineReq(val minutes: Int? = null)

/** Sesión gráfica del PC: "login" (pantalla de inicio de sesión), "locked" o "unlocked". */
@Serializable
data class SessionStateResponse(
    val state: String = "",
    val session: String? = null,
    val type: String? = null,
)

@Serializable
data class WolInterface(
    val name: String = "",
    val mac: String = "",
    val up: Boolean = false,
    val default: Boolean = false,
)

@Serializable
data class WolInfoResponse(
    val interfaces: List<WolInterface> = emptyList(),
    val broadcasts: List<String> = emptyList(),
)

@Serializable
data class TerminalResponse(
    val stdout: String = "",
    val stderr: String = "",
    val exit: Int = 0,
    val truncated: Boolean = false,
    val error: String? = null,
)

@Serializable
data class ClipboardResponse(
    val text: String = "",
    val error: String? = null,
)

@Serializable
data class NiriOutput(val name: String, val label: String, val on: Boolean)

@Serializable
data class ConsolaEstado(val available: Boolean = false, val active: Boolean = false)

@Serializable
data class ScreensResponse(
    val outputs: List<NiriOutput>,
    val error: String? = null,
    val compositor: String? = null,
    // Ids de comandos de ventana que soporta el escritorio activo (backend
    // nuevo). Vacío con un backend viejo: la app muestra todos los botones.
    val commands: List<String> = emptyList(),
)

@Serializable
data class MediaPlayersResponse(val players: List<String>)

@Serializable
data class MediaStatus(
    val status: String = "?",
    val title: String = "",
    val artist: String = "",
    val album: String = "",
)

@Serializable
data class NeighborEntry(
    val ip: String,
    val mac: String = "",
    val dev: String = "",
    val state: String = "",
)

@Serializable
data class NetNeighborsResponse(
    val gateway: String = "",
    val neighbors: List<NeighborEntry> = emptyList(),
)

@Serializable
data class VpsHostEntry(
    val alias: String,
    @SerialName("ssh_alias") val sshAlias: String = "",
    /** Nombre para mostrar ("Personal", "Trabajo"); el backend manda el alias si no hay. */
    val label: String = "",
)

@Serializable
data class VpsListResponse(val hosts: List<VpsHostEntry>)

/** Uso de disco o de memoria de un servidor. */
@Serializable
data class VpsUsage(
    @SerialName("total_g") val totalG: Double = 0.0,
    @SerialName("used_g") val usedG: Double = 0.0,
    val pct: Double = 0.0,
)

@Serializable
data class VpsContainer(val name: String, val state: String = "", val status: String = "")

/** Estado de un servidor ya interpretado por el backend. */
@Serializable
data class VpsInfo(
    val hostname: String = "",
    @SerialName("uptime_s") val uptimeS: Double = 0.0,
    val load: List<Double> = emptyList(),
    val cores: Int = 0,
    val disk: VpsUsage? = null,
    val mem: VpsUsage? = null,
    val containers: List<VpsContainer> = emptyList(),
)

@Serializable
data class VpsSummary(
    val alias: String,
    val output: String = "",
    val error: String? = null,
    val label: String = "",
    /** `null` con backends antiguos o con un `summary_cmd` propio: queda [output]. */
    val info: VpsInfo? = null,
)

@Serializable
data class Game(
    val appid: String,
    val name: String,
    /** `true` si es un juego que no es de Steam, agregado a mano a la
     *  biblioteca. Su [appid] es el id largo con que Steam lo lanza. */
    val shortcut: Boolean = false,
    /** Id corto del juego que no es de Steam: con ese figura en "jugando ahora". */
    @SerialName("shortcut_id") val shortcutId: String = "",
    /** `true` si el PC tiene carátula para este juego. */
    val cover: Boolean = false,
)

@Serializable
data class GamesResponse(
    @SerialName("use_gamescope") val useGamescope: Boolean = true,
    val games: List<Game>,
)

@Serializable
data class AppEntry(
    val name: String,
    val label: String,
    val cmd: List<String> = emptyList(),
    /** El backend tiene ícono para esta app en /api/v1/apps/{name}/icon. */
    val icon: Boolean = false,
)

@Serializable
data class AppsResponse(val apps: List<AppEntry>)

@Serializable
data class SharedDir(val idx: Int, val path: String, val label: String)

@Serializable
data class FilesIndexResponse(
    val enabled: Boolean = true,
    @SerialName("upload_to") val uploadTo: String = "",
    @SerialName("max_upload_mb") val maxUploadMb: Int = 0,
    val dirs: List<SharedDir> = emptyList(),
)

@Serializable
data class FileEntry(
    val name: String,
    val size: Long,
    val mtime: Long,
    @SerialName("is_dir") val isDir: Boolean = false,
)

@Serializable
data class FilesListResponse(
    val enabled: Boolean = true,
    @SerialName("dir_idx") val dirIdx: Int = 0,
    val rel: String = "",
    val path: String = "",
    val files: List<FileEntry> = emptyList(),
    val error: String? = null,
)

/** Bodies de las acciones de gestión de archivos (kotlinx no serializa
 *  mapas heterogéneos, así que cada acción usa su propio DTO). */
@Serializable
data class FilesOpReq(val dir: Int, val rel: String, val name: String)

@Serializable
data class FilesRenameReq(
    val dir: Int,
    val rel: String,
    val name: String,
    @SerialName("new_name") val newName: String,
)

@Serializable
data class FilesDeleteReq(
    val dir: Int,
    val rel: String,
    val name: String,
    val recursive: Boolean,
)

@Serializable
data class FilesMkdirReq(val dir: Int, val rel: String, val name: String)

@Serializable
data class FileUploadResponse(
    val result: String = "",
    val error: String? = null,
    @SerialName("saved_as") val savedAs: String? = null,
    val path: String? = null,
    val size: Long? = null,
)

@Serializable
data class ThemeColors(
    val background: String,
    val surface: String,
    val surfaceHigh: String,
    val onSurface: String,
    val onSurfaceMuted: String,
    val yellow: String,
    val magenta: String,
    val cyan: String,
    val green: String,
    val red: String,
    val orange: String,
)

@Serializable
data class ThemeDef(
    val id: String,
    val name: String,
    val category: String = "",
    val dark: Boolean = true,
    val font: String = "default",
    val iconStyle: String = "outlined",
    val corner: Int = 12,
    val border: Int = 1,
    val backgroundImage: String = "",
    val backgroundImages: List<String> = emptyList(),
    val backgroundEffect: String = "",
    /** Prefijo decorativo de titulares: "auto" | "none" | prefijo propio. */
    val chrome: String = "auto",
    val colors: ThemeColors,
)

@Serializable
data class ThemesResponse(
    val dir: String = "",
    val themes: List<ThemeDef> = emptyList(),
)

@Serializable
data class ActionResult(
    val result: String = "",
    val error: String? = null,
    // campos opcionales por endpoint (no todos vienen siempre):
    val action: String? = null,
    val unit: String? = null,
    val pid: String? = null,
    val sink: String? = null,
    val output: String? = null,
    val player: String? = null,
    val app: String? = null,
    val appid: String? = null,
    val alias: String? = null,
    val mac: String? = null,
    val chars: Int? = null,
) {
    val ok: Boolean get() = result.lowercase() in setOf("ok", "started")
}

/** Eventos del stream SSE — algunos campos llegan según el `type`. */
@Serializable
data class SseEvent(
    val type: String,
    val ts: Long = 0,
    val version: String? = null,
    @SerialName("boot_id") val bootId: String? = null,
    // metric_tick
    @SerialName("cpu_pct") val cpuPct: Double? = null,
    @SerialName("ram_pct") val ramPct: Double? = null,
    @SerialName("gpu_pct") val gpuPct: Double? = null,
    @SerialName("cpu_temp") val cpuTemp: Double? = null,
    @SerialName("gpu_temp") val gpuTemp: Double? = null,
    val load1: Double? = null,
    @SerialName("disk_pct") val diskPct: Double? = null,
    val live: Boolean? = null,
    // service_failed
    val unit: String? = null,
    // session_new
    val session: String? = null,
    // boot
    val hostname: String? = null,
    @SerialName("uptime_s") val uptimeS: Double? = null,
    val quote: String? = null,
    // resume
    @SerialName("gap_s") val gapS: Double? = null,
    // alert (legacy from bot)
    val key: String? = null,
    val value: Double? = null,
    val title: String? = null,
    @SerialName("value_str") val valueStr: String? = null,
    val snap: JsonElement? = null,
    // sudo_request
    val rid: String? = null,
    val prompt: String? = null,
    val command: String? = null,
    @SerialName("timeout_s") val timeoutS: Int? = null,
    // Enlace: aviso / portapapeles / archivo / media_estado
    val id: String? = null,
    val body: String? = null,
    val text: String? = null,
    val name: String? = null,
    val size: Long? = null,
    val mime: String? = null,
    val player: String? = null,
    val status: String? = null,
    val artist: String? = null,
    val album: String? = null,
    @SerialName("art_url") val artUrl: String? = null,
    @SerialName("length_ms") val lengthMs: Long? = null,
)

// ─── Enlace (reemplazo de KDE Connect) ───────────────────────────────────────

@Serializable
data class EnlaceNotif(
    val key: String,
    val app: String,
    @SerialName("package") val pkg: String,
    val title: String,
    val text: String,
    val icon: String = "",
)

@Serializable
data class EnlaceClave(val key: String)

@Serializable
data class EnlaceTexto(val text: String)

@Serializable
data class EnlaceUrl(val url: String)

@Serializable
data class EnlaceEstado(
    val name: String,
    val battery: Int?,
    val charging: Boolean,
    val ips: List<String>,
)

@Serializable
data class EnlaceLlamada(val state: String)

@Serializable
data class EnlaceSubida(
    val result: String = "",
    val path: String? = null,
    val error: String? = null,
)

// ─── Memorias (visor de solo lectura de la base del CLI `mem`) ───────────────

@Serializable
data class MemoriaRow(
    val id: Int,
    val tipo: String,
    val nombre: String,
    val resumen: String,
    val contenido: String,
    val tags: String = "",
    val activo: Int = 1,
    val creado: String,
    val actualizado: String,
    val dispositivo: String = "compartida",
)

@Serializable
data class MemoriasResponse(
    val enabled: Boolean = true,
    val total: Int = 0,
    val error: String? = null,
    val memorias: List<MemoriaRow> = emptyList(),
)

@Serializable
data class PedidoRow(
    val id: Int,
    val titulo: String,
    val detalle: String = "",
    val estado: String,
    val prioridad: String,
    val vence: String = "",
    val notas: String = "",
    val creado: String,
    val actualizado: String,
    val completado: String = "",
)

@Serializable
data class PedidosResponse(
    val total: Int = 0,
    val error: String? = null,
    val pedidos: List<PedidoRow> = emptyList(),
)

// ─── Docker (contenedores) ───────────────────────────────────────────────────

@Serializable
data class DockerContainer(
    val id: String = "",
    val name: String,
    val image: String = "",
    val state: String = "",
    val status: String = "",
    val ports: String = "",
)

@Serializable
data class DockerResponse(
    val enabled: Boolean = true,
    val total: Int = 0,
    val error: String? = null,
    val containers: List<DockerContainer> = emptyList(),
)

@Serializable
data class DockerLogsResponse(
    val name: String = "",
    val error: String? = null,
    val lines: List<String> = emptyList(),
)

// ─── Calendario ──────────────────────────────────────────────────────────────

@Serializable
data class CalEvent(
    val id: Int,
    val titulo: String,
    val descripcion: String = "",
    val ubicacion: String = "",
    /** ISO local: "YYYY-MM-DD" (todo el día) o "YYYY-MM-DDTHH:MM". */
    val inicio: String,
    val fin: String = "",
    @SerialName("todo_el_dia") val todoElDia: Boolean = false,
    val color: String = "",
    @SerialName("recordatorio_min") val recordatorioMin: Int? = null,
    val creado: String = "",
    val actualizado: String = "",
) {
    /** Porción de fecha (YYYY-MM-DD) del inicio. */
    val fecha: String get() = inicio.take(10)
    /** Hora HH:MM si el evento tiene hora, "" si es de todo el día. */
    val hora: String get() = if (inicio.length >= 16) inicio.substring(11, 16) else ""
}

@Serializable
data class CalendarResponse(
    val enabled: Boolean = true,
    val total: Int = 0,
    val eventos: List<CalEvent> = emptyList(),
)

/** Body para crear/editar un evento. */
@Serializable
data class CalEventReq(
    val titulo: String,
    val inicio: String,
    val descripcion: String = "",
    val ubicacion: String = "",
    val fin: String = "",
    @SerialName("todo_el_dia") val todoElDia: Boolean = false,
    val color: String = "",
    @SerialName("recordatorio_min") val recordatorioMin: Int? = null,
)

// ─── Transmitir (Sunshine + Moonlight) ───────────────────────────────────────

/** Una app que ofrece Sunshine; [id] es el mismo que Sunshine le da. */
@Serializable
data class StreamApp(
    val nombre: String = "",
    val id: String = "",
)

/** GET /api/v1/stream y POST /api/v1/stream/preparar (este trae result y pasos). */
@Serializable
data class StreamEstado(
    val instalado: Boolean = false,
    val activo: Boolean = false,
    val uniqueid: String = "",
    val host: String = "",
    val sesion: String? = null,
    val apps: List<StreamApp> = emptyList(),
    val result: String? = null,
    val pasos: List<String> = emptyList(),
    val error: String? = null,
)
