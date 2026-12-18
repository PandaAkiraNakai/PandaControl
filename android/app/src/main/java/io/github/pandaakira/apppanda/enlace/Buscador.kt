package io.github.pandaakira.apppanda.enlace

import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.media.AudioAttributes
import android.media.AudioManager
import android.media.MediaPlayer
import android.media.RingtoneManager
import android.os.Handler
import android.os.Looper
import androidx.core.app.NotificationCompat
import io.github.pandaakira.apppanda.MainActivity
import io.github.pandaakira.apppanda.R

/**
 * "Buscar el celu": un PC lo hace sonar (panda sonar). Suena la alarma a todo
 * volumen, aunque esté en silencio, hasta tocar Detener o 60 s.
 */
object Buscador {

    private const val NOTIF_ID = 40_001
    const val ACCION_DETENER = "io.github.pandaakira.apppanda.SONAR_DETENER"

    private var player: MediaPlayer? = null
    private var volumenPrevio = -1
    private val handler = Handler(Looper.getMainLooper())
    private val corte = Runnable { detenerInterno(null) }

    fun sonar(ctx: Context, pc: String) {
        val app = ctx.applicationContext
        detenerInterno(app)
        val am = app.getSystemService(AudioManager::class.java)
        if (am != null) {
            volumenPrevio = am.getStreamVolume(AudioManager.STREAM_ALARM)
            am.setStreamVolume(AudioManager.STREAM_ALARM, am.getStreamMaxVolume(AudioManager.STREAM_ALARM), 0)
        }
        val uri = RingtoneManager.getDefaultUri(RingtoneManager.TYPE_ALARM)
            ?: RingtoneManager.getDefaultUri(RingtoneManager.TYPE_RINGTONE)
        player = runCatching {
            MediaPlayer().apply {
                setAudioAttributes(
                    AudioAttributes.Builder()
                        .setUsage(AudioAttributes.USAGE_ALARM)
                        .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
                        .build(),
                )
                setDataSource(app, uri)
                isLooping = true
                prepare()
                start()
            }
        }.getOrNull()
        if (player == null && am != null && volumenPrevio >= 0) {
            // No se pudo reproducir: devolver el volumen como estaba.
            runCatching { am.setStreamVolume(AudioManager.STREAM_ALARM, volumenPrevio, 0) }
            volumenPrevio = -1
        }
        handler.postDelayed(corte, 60_000)

        val detener = PendingIntent.getBroadcast(
            app, 1, Intent(app, DetenerReceiver::class.java).setAction(ACCION_DETENER),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val abrir = PendingIntent.getActivity(
            app, 2, Intent(app, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val n = NotificationCompat.Builder(app, EnlaceServicio.CH_SONAR)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle("¡Aquí estoy!")
            .setContentText("$pc está buscando el celu")
            .setPriority(NotificationCompat.PRIORITY_MAX)
            .setCategory(NotificationCompat.CATEGORY_ALARM)
            .setOngoing(true)
            .setSilent(true)
            .setFullScreenIntent(abrir, true)
            .setDeleteIntent(detener)
            .addAction(0, "Detener", detener)
            .build()
        app.getSystemService(NotificationManager::class.java)?.notify(NOTIF_ID, n)
    }

    fun detener(ctx: Context) = detenerInterno(ctx.applicationContext)

    private fun detenerInterno(ctx: Context?) {
        handler.removeCallbacks(corte)
        player?.let { runCatching { it.stop(); it.release() } }
        val habia = player != null
        player = null
        val c = ctx ?: appRef
        if (c != null) {
            if (habia && volumenPrevio >= 0) {
                runCatching {
                    c.getSystemService(AudioManager::class.java)
                        ?.setStreamVolume(AudioManager.STREAM_ALARM, volumenPrevio, 0)
                }
            }
            c.getSystemService(NotificationManager::class.java)?.cancel(NOTIF_ID)
        }
        if (habia) volumenPrevio = -1
        if (ctx != null) appRef = ctx
    }

    @Volatile private var appRef: Context? = null

    class DetenerReceiver : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            detener(context)
        }
    }
}
