package io.github.pandaakira.apppanda.enlace

import android.app.Notification
import android.content.ComponentName
import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.provider.Settings
import android.service.notification.NotificationListenerService
import android.service.notification.StatusBarNotification
import android.util.Base64
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.models.EnlaceNotif
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import java.io.ByteArrayOutputStream
import java.util.concurrent.ConcurrentHashMap

/**
 * Notificaciones del celu → escritorio de los PCs (Noctalia las dibuja).
 * Se salta las persistentes, los resúmenes de grupo, los reproductores, las
 * de esta app y las de las apps excluidas en Ajustes.
 */
class NotifListener : NotificationListenerService() {

    companion object {
        fun permitido(ctx: Context): Boolean {
            val habilitados = Settings.Secure.getString(ctx.contentResolver, "enabled_notification_listeners") ?: ""
            val yo = ComponentName(ctx, NotifListener::class.java).flattenToString()
            return habilitados.split(':').any { it == yo }
        }
    }

    private val app get() = application as PandaApp

    /** Clave → huella del contenido ya enviado (las apps re-publican igual). */
    private val enviadas = ConcurrentHashMap<String, Int>()
    private val iconos = ConcurrentHashMap<String, String>()

    override fun onNotificationPosted(sbn: StatusBarNotification) {
        val n = sbn.notification ?: return
        if (sbn.packageName == packageName) return
        if (sbn.isOngoing || n.flags and Notification.FLAG_ONGOING_EVENT != 0) return
        if (n.flags and Notification.FLAG_GROUP_SUMMARY != 0) return
        // Las que la app marcó como secretas no salen del celu.
        if (n.visibility == Notification.VISIBILITY_SECRET) return
        if (n.flags and Notification.FLAG_FOREGROUND_SERVICE != 0) return
        val ex = n.extras ?: return
        if (ex.containsKey(Notification.EXTRA_MEDIA_SESSION)) return
        if (n.category == Notification.CATEGORY_PROGRESS || n.category == Notification.CATEGORY_TRANSPORT) return

        val titulo = ex.getCharSequence(Notification.EXTRA_TITLE)?.toString()?.trim().orEmpty()
        val lineas = ex.getCharSequenceArray(Notification.EXTRA_TEXT_LINES)
        val texto = (ex.getCharSequence(Notification.EXTRA_BIG_TEXT)
            ?: lineas?.lastOrNull()
            ?: ex.getCharSequence(Notification.EXTRA_TEXT))?.toString()?.trim().orEmpty()
        if (titulo.isEmpty() && texto.isEmpty()) return

        val huella = (titulo + "\u0000" + texto).hashCode()
        if (enviadas[sbn.key] == huella) return

        val pkg = sbn.packageName
        app.appScope.launch {
            val s = app.settings
            if (!s.enlaceNotifs.first() || pkg in s.enlaceExcluidas.first()) return@launch
            enviadas[sbn.key] = huella
            if (enviadas.size > 1000) enviadas.clear()
            val nombreApp = etiqueta(pkg)
            val body = EnlaceNotif(
                key = sbn.key, app = nombreApp, pkg = pkg,
                title = titulo.take(200), text = texto.take(1000), icon = icono(pkg),
            )
            app.enlace.aTodos { _, api -> api.enlaceNotif(body) }
        }
    }

    override fun onNotificationRemoved(sbn: StatusBarNotification) {
        val key = sbn.key
        if (enviadas.remove(key) == null) return
        app.enlace.aTodosAsync { _, api -> api.enlaceNotifQuitar(key) }
    }

    private fun etiqueta(pkg: String): String = runCatching {
        val pm = packageManager
        pm.getApplicationLabel(pm.getApplicationInfo(pkg, 0)).toString()
    }.getOrDefault(pkg)

    /** Ícono de la app en PNG de 96 px, en base64 (cacheado por paquete). */
    private fun icono(pkg: String): String = iconos.getOrPut(pkg) {
        runCatching {
            val d = packageManager.getApplicationIcon(pkg)
            val bmp = Bitmap.createBitmap(96, 96, Bitmap.Config.ARGB_8888)
            val c = Canvas(bmp)
            d.setBounds(0, 0, 96, 96)
            d.draw(c)
            val out = ByteArrayOutputStream()
            bmp.compress(Bitmap.CompressFormat.PNG, 100, out)
            bmp.recycle()
            Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP)
        }.getOrDefault("")
    }
}
