package io.github.pandaakira.apppanda.ui.components

import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlin.math.roundToInt

/**
 * Formatos de datos para mostrar al usuario. Todo lo que sale en pantalla pasa
 * por aquí, para que un mismo dato se lea igual en Inicio, Monitor y el resto:
 * porcentajes sin decimales de ruido, tamaños con la unidad que toca, tiempos
 * en palabras ("4 h 29 min") y errores de red traducidos a algo accionable.
 */

/** Separador decimal de Chile y de casi todo el mundo hispano: la coma. */
private val es = Locale("es", "CL")

private fun num(v: Double, decimals: Int): String = String.format(es, "%.${decimals}f", v)

/** "51 %". Sin decimales: en un vistazo, 50,6 y 51 dicen lo mismo. */
fun fmtPct(v: Double): String = "${v.roundToInt()} %"

/** "71 °C". */
fun fmtTemp(c: Double): String = "${c.roundToInt()} °C"

/** Tamaño a partir de gigabytes: "5,8 GB", "462 GB", "1,82 TB". */
fun fmtGb(g: Double): String = when {
    g >= 1000 -> "${num(g / 1024, 2)} TB"
    g >= 100 -> "${num(g, 0)} GB"
    g >= 1 -> "${num(g, 1)} GB"
    else -> "${num(g * 1024, 0)} MB"
}

/** "12,9 de 30,7 GB": los dos valores comparten unidad para compararlos. */
fun fmtGbOf(used: Double, total: Double): String = when {
    total >= 1000 -> "${num(used / 1024, 2)} de ${num(total / 1024, 2)} TB"
    total >= 100 -> "${num(used, 0)} de ${num(total, 0)} GB"
    total >= 1 -> "${num(used, 1)} de ${num(total, 1)} GB"
    else -> "${num(used * 1024, 0)} de ${num(total * 1024, 0)} MB"
}

/** Tamaño a partir de bytes: "13,5 GB", "146 MB", "84 B". */
fun fmtBytes(v: Double): String = when {
    v >= 1_073_741_824 -> "${num(v / 1_073_741_824, if (v >= 107_374_182_400) 0 else 1)} GB"
    v >= 1_048_576 -> "${num(v / 1_048_576, if (v >= 104_857_600) 0 else 1)} MB"
    v >= 1024 -> "${num(v / 1024, 0)} KB"
    else -> "${num(v, 0)} B"
}

/** Velocidad a partir de bytes por segundo: "2,4 MB/s", "27 KB/s", "0 KB/s". */
fun fmtRate(v: Double): String = when {
    v >= 1_048_576 -> "${num(v / 1_048_576, 1)} MB/s"
    v >= 1024 -> "${num(v / 1024, 0)} KB/s"
    v >= 1 -> "${num(v, 0)} B/s"
    else -> "0 KB/s"
}

/** Duración en palabras: "3 d 4 h", "4 h 29 min", "12 min", "menos de 1 min". */
fun fmtDuration(seconds: Double): String {
    val s = seconds.toLong().coerceAtLeast(0)
    val d = s / 86_400
    val h = (s % 86_400) / 3_600
    val m = (s % 3_600) / 60
    return when {
        d > 0 -> if (h > 0) "$d d $h h" else "$d d"
        h > 0 -> if (m > 0) "$h h $m min" else "$h h"
        m > 0 -> "$m min"
        else -> "menos de 1 min"
    }
}

/** Número con decimales según la configuración regional ("11,40"). */
fun fmtNum(v: Double, decimals: Int = 2): String = num(v, decimals)

/** Hora de un evento (epoch en segundos o milisegundos): "14:32". */
fun fmtClock(ts: Long): String {
    if (ts <= 0) return ""
    val ms = if (ts < 100_000_000_000L) ts * 1000 else ts
    return SimpleDateFormat("HH:mm", es).format(Date(ms))
}

/** Fecha ISO ("2027-01-09" o "2027-01-09 14:05:00") al formato de Chile:
 *  "09-01-2027", con la hora si venía. Lo que no reconoce lo deja igual. */
fun fmtDate(iso: String): String {
    val m = Regex("""^(\d{4})-(\d{2})-(\d{2})(?:[T ](\d{2}):(\d{2}).*)?$""").matchEntire(iso.trim())
        ?: return iso
    val (y, mo, d, h, mi) = m.destructured
    return "$d-$mo-$y" + if (h.isNotEmpty()) " $h:$mi" else ""
}

/**
 * Traduce un error técnico (excepción de red, código HTTP) a una frase que
 * dice qué pasó y qué hacer. Si no reconoce el error devuelve `null` y la
 * pantalla muestra el texto original.
 */
fun friendlyError(raw: String): String? {
    val t = raw.lowercase()
    // Los códigos HTTP solo cuentan si vienen como tal ("404 Not Found",
    // "status: 404"), no si el número o la frase aparecen dentro del mensaje
    // de un programa: "Unit x.service not found" es de systemd, no un 404.
    fun http(code: String, phrase: String) =
        t == phrase || "$code $phrase" in t || "status: $code" in t ||
            "status=$code" in t || "http $code" in t
    UNIT_NOT_FOUND.find(raw)?.let { m ->
        return "Al PC le falta la unidad de systemd ${m.groupValues[1]}. " +
            "Hay que instalarla para usar esta acción."
    }
    return when {
        http("401", "unauthorized") ->
            "El PC rechazó el token. Revisa el token del perfil en Sistema, Ajustes."
        http("403", "forbidden") ->
            "El PC no permite esta acción desde este dispositivo."
        http("404", "not found") ->
            "El servicio del PC no tiene esta función. Puede que le falte una actualización."
        http("500", "internal server error") || http("502", "bad gateway") ||
            http("503", "service unavailable") ->
            "El servicio del PC tuvo un error interno. Vuelve a intentarlo en un momento."
        "access denied" in t || "interactive authentication required" in t ->
            "El PC no le permite esta acción al servicio de Panda Control (falta el permiso en polkit)."
        "timeout" in t || "timed out" in t ->
            "El PC no respondió a tiempo. Puede estar apagado, suspendido o sin conexión."
        "unable to resolve" in t || "unknownhost" in t || "no address" in t ->
            "No se encontró la dirección del PC. Revisa el host del perfil en Ajustes."
        "failed to connect" in t || "connection refused" in t || "econnrefused" in t ||
            "unreachable" in t || "no route" in t || "connectexception" in t ->
            "No hay conexión con el PC. Revisa que esté encendido y que Tailscale " +
                "esté activo en el celular."
        "chunked stream" in t || "connection reset" in t || "broken pipe" in t ||
            "unexpected end" in t || "socket closed" in t || "software caused" in t ->
            "Se cortó la conexión con el PC. Se reintenta sola en unos segundos."
        else -> null
    }
}

private val UNIT_NOT_FOUND = Regex("""Unit (\S+) (?:not found|could not be found)""")
