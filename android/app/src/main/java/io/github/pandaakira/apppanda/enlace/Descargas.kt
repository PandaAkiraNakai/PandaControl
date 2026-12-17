package io.github.pandaakira.apppanda.enlace

import android.app.NotificationManager
import android.app.PendingIntent
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.os.Environment
import android.provider.MediaStore
import androidx.core.app.NotificationCompat
import io.github.pandaakira.apppanda.R
import io.github.pandaakira.apppanda.data.Profile
import io.github.pandaakira.apppanda.data.models.SseEvent
import java.util.Collections

/** Archivos PC → celu: se bajan a Descargas/PandaControl (MediaStore). */
object Descargas {

    private const val NOTIF_BASE = 30_000
    private val enCurso = Collections.synchronizedSet(mutableSetOf<String>())
    private val hechos = Collections.synchronizedSet(LinkedHashSet<String>())

    suspend fun bajar(ctx: Context, hub: EnlaceHub, p: Profile, evt: SseEvent) {
        val id = evt.id ?: return
        val clave = "${p.id}/$id"
        if (clave in hechos || !enCurso.add(clave)) return
        val nombre = (evt.name ?: "archivo").replace('/', '_')
        val mime = evt.mime ?: "application/octet-stream"
        val nm = ctx.getSystemService(NotificationManager::class.java)
        val notifId = NOTIF_BASE + (clave.hashCode() and 0x3fff)
        val pc = p.name.ifBlank { evt.hostname ?: "PC" }
        nm?.notify(
            notifId,
            NotificationCompat.Builder(ctx, EnlaceServicio.CH_ARCHIVOS)
                .setSmallIcon(R.mipmap.ic_launcher)
                .setContentTitle("Recibiendo de $pc")
                .setContentText(nombre)
                .setProgress(0, 0, true)
                .setOngoing(true)
                .setSilent(true)
                .build(),
        )
        val cr = ctx.contentResolver
        val valores = ContentValues().apply {
            put(MediaStore.Downloads.DISPLAY_NAME, nombre)
            put(MediaStore.Downloads.MIME_TYPE, mime)
            put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/PandaControl")
            put(MediaStore.Downloads.IS_PENDING, 1)
        }
        val uri = runCatching { cr.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, valores) }.getOrNull()
        var ok = false
        try {
            if (uri != null) {
                val n = cr.openOutputStream(uri)?.use { out -> hub.api(p).enlaceArchivo(id, out) } ?: -1L
                ok = n >= 0 && (evt.size == null || n == evt.size)
                if (ok) {
                    cr.update(uri, ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }, null, null)
                }
            }
        } catch (_: Exception) {
            ok = false
        } finally {
            enCurso.remove(clave)
            if (!ok && uri != null) runCatching { cr.delete(uri, null, null) }
        }
        val b = NotificationCompat.Builder(ctx, EnlaceServicio.CH_ARCHIVOS)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setAutoCancel(true)
        if (ok && uri != null) {
            hechos.add(clave)
            if (hechos.size > 200) hechos.remove(hechos.first())
            val abrir = Intent(Intent.ACTION_VIEW).setDataAndType(uri, mime)
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
            val pi = PendingIntent.getActivity(
                ctx, notifId, Intent.createChooser(abrir, nombre).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
            )
            b.setContentTitle("Recibido de $pc").setContentText("$nombre · Descargas/PandaControl")
                .setContentIntent(pi)
        } else {
            b.setContentTitle("No se pudo recibir de $pc").setContentText(nombre)
        }
        nm?.notify(notifId, b.build())
    }
}
