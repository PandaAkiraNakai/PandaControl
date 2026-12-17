package io.github.pandaakira.apppanda.enlace

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import android.telephony.TelephonyCallback
import android.telephony.TelephonyManager
import androidx.core.content.ContextCompat
import io.github.pandaakira.apppanda.PandaApp
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking

/**
 * Pausa la música de los PCs cuando entra o empieza una llamada y la
 * reanuda al colgar (lo hacía el plugin "Pausar multimedia" de KDE Connect).
 * Solo lee el estado de la llamada (READ_PHONE_STATE), nunca el número.
 */
class LlamadaVigia(private val ctx: Context, private val app: PandaApp) {

    private var callback: TelephonyCallback? = null
    private var ultimo = "libre"

    fun permitido(): Boolean =
        ContextCompat.checkSelfPermission(ctx, Manifest.permission.READ_PHONE_STATE) ==
            PackageManager.PERMISSION_GRANTED

    fun start() {
        if (callback != null || Build.VERSION.SDK_INT < Build.VERSION_CODES.S || !permitido()) return
        val activo = runBlocking { app.settings.enlaceLlamadas.first() }
        if (!activo) return
        val tm = ctx.getSystemService(TelephonyManager::class.java) ?: return
        val cb = object : TelephonyCallback(), TelephonyCallback.CallStateListener {
            override fun onCallStateChanged(state: Int) {
                val e = when (state) {
                    TelephonyManager.CALL_STATE_RINGING -> "sonando"
                    TelephonyManager.CALL_STATE_OFFHOOK -> "en_curso"
                    else -> "libre"
                }
                if (e == ultimo) return
                ultimo = e
                app.enlace.aTodosAsync { _, api -> api.enlaceLlamada(e) }
            }
        }
        runCatching {
            tm.registerTelephonyCallback(ctx.mainExecutor, cb)
            callback = cb
        }
    }

    fun stop() {
        val cb = callback ?: return
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            runCatching { ctx.getSystemService(TelephonyManager::class.java)?.unregisterTelephonyCallback(cb) }
        }
        callback = null
    }
}
