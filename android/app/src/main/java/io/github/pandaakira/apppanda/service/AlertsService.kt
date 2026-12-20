package io.github.pandaakira.apppanda.service

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager
import android.media.AudioAttributes
import android.media.Ringtone
import android.media.RingtoneManager
import android.net.Uri
import androidx.core.app.NotificationCompat
import io.github.pandaakira.apppanda.MainActivity
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.R
import io.github.pandaakira.apppanda.data.NotifCategory
import io.github.pandaakira.apppanda.data.SudoPending
import io.github.pandaakira.apppanda.data.models.SseEvent
import io.github.pandaakira.apppanda.enlace.EnlaceServicio
import io.github.pandaakira.apppanda.enlace.PortapapelesActivity
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.launch

/**
 * ForegroundService que mantiene las conexiones SSE con los backends (via
 * PandaRepository) y muestra notificaciones del sistema: alertas, servicios
 * failed, boot y resume del PC activo, y solicitudes sudo de TODOS los PCs.
 *
 * Se activa/desactiva desde Ajustes con el toggle "Notificaciones push".
 * Al desactivar, llamar STOP con startService(intent.setAction(STOP_ACTION))
 * y el service se detiene a sí mismo.
 */
class AlertsService : Service() {

    companion object {
        const val CHANNEL_SERVICE = "panda-service"
        const val CHANNEL_ALERTS = "panda-alertas-retro"
        const val CHANNEL_SUDO = "panda-sudo-retro"
        const val ONGOING_ID = 1
        const val SUDO_NOTIF_BASE = 9000
        private const val MAX_ANNOUNCED_SUDO = 200
        const val ACTION_START = "io.github.pandaakira.apppanda.START"
        const val ACTION_STOP = "io.github.pandaakira.apppanda.STOP"

        fun start(context: Context) {
            val intent = Intent(context, AlertsService::class.java).setAction(ACTION_START)
            context.startForegroundService(intent)
        }

        fun stop(context: Context) {
            val intent = Intent(context, AlertsService::class.java).setAction(ACTION_STOP)
            context.startService(intent)
        }

        /** Id de notificación estable por solicitud (PC + rid). */
        fun sudoNotifId(key: String): Int = SUDO_NOTIF_BASE + (key.hashCode() and 0x7fff)
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var collectorJob: Job? = null
    private var enlace: EnlaceServicio? = null

    /** Claves de solicitudes sudo ya notificadas (orden de llegada). */
    private val announcedSudo = LinkedHashSet<String>()
    private var nextNotifId = 100
    private var activeSudoRingtone: Ringtone? = null

    /** Categorías silenciadas por el usuario en Ajustes. Se actualiza en vivo
     *  desde DataStore. @Volatile porque se lee desde el collector del SSE. */
    @Volatile private var mutedNotifs: Set<String> = emptySet()

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        createChannels()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                stopSelf()
                return START_NOT_STICKY
            }
            else -> startInForeground()
        }
        return START_STICKY
    }

    private fun startInForeground() {
        val notif = buildOngoing()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(
                ONGOING_ID, notif,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC,
            )
        } else {
            startForeground(ONGOING_ID, notif)
        }
        if (collectorJob == null) {
            val app = applicationContext as PandaApp
            collectorJob = scope.launch {
                launch { app.repository.events.collect { evt -> handleEvent(evt) } }
                // Sudo de todos los PCs, no solo del activo: si no, un sudo del
                // laptop con la torre seleccionada nunca llegaba.
                launch { app.repository.sudoRequests.collect { req -> handleSudoRequest(req) } }
                // Enlace (reemplazo de KDE Connect): eventos de TODOS los PCs.
                launch { app.repository.enlaceEvents.collect { pe -> enlace?.manejar(pe) } }
            }
            val e = EnlaceServicio(this, scope)
            enlace = e
            app.enlaceServicio = e
            e.start()
            // Mantiene el filtro de categorías al día sin releer DataStore por
            // cada evento.
            scope.launch {
                app.settings.mutedNotifs.collect { mutedNotifs = it }
            }
        }
    }

    override fun onDestroy() {
        enlace?.stop()
        (applicationContext as PandaApp).enlaceServicio = null
        enlace = null
        collectorJob?.cancel()
        scope.cancel()
        super.onDestroy()
    }

    // ─── Notification handling ───────────────────────────────────────────────

    private fun createChannels() {
        val nm = getSystemService(NotificationManager::class.java) ?: return
        Tonos.borrarCanalesViejos(nm)
        nm.createNotificationChannel(
            NotificationChannel(
                CHANNEL_SERVICE, "Conexión con tus PCs",
                NotificationManager.IMPORTANCE_LOW,
            ).apply { description = "Mantiene la app conectada en segundo plano." },
        )
        nm.createNotificationChannel(
            NotificationChannel(
                CHANNEL_ALERTS, "Alertas del PC",
                NotificationManager.IMPORTANCE_HIGH,
            ).apply {
                description = "Uso alto de CPU, RAM o temperatura, servicios caídos y arranques."
                setSound(
                    Tonos.aviso(this@AlertsService),
                    AudioAttributes.Builder()
                        .setUsage(AudioAttributes.USAGE_NOTIFICATION)
                        .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
                        .build(),
                )
            },
        )
        // Canal especial para solicitudes sudo: importancia máxima, sonido
        // de llamada, vibración.
        val sudoChannel = NotificationChannel(
            CHANNEL_SUDO, "Pedidos de sudo",
            NotificationManager.IMPORTANCE_HIGH,
        ).apply {
            description = "Aprobar o rechazar un comando de administrador."
            enableVibration(true)
            vibrationPattern = longArrayOf(0, 300, 200, 300, 200, 300)
            val ringtone = Tonos.sudo(this@AlertsService)
            val audio = AudioAttributes.Builder()
                .setUsage(AudioAttributes.USAGE_NOTIFICATION_RINGTONE)
                .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
                .build()
            setSound(ringtone, audio)
        }
        nm.createNotificationChannel(sudoChannel)
    }

    private fun openAppPendingIntent(): PendingIntent {
        val intent = Intent(this, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        return PendingIntent.getActivity(
            this, 0, intent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
    }

    private fun buildOngoing(): Notification {
        return NotificationCompat.Builder(this, CHANNEL_SERVICE)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle("Panda Control")
            .setContentText("Enlazado con tus PCs")
            .setOngoing(true)
            .addAction(
                0, "Enviar portapapeles",
                PendingIntent.getActivity(
                    this, 7, PortapapelesActivity.intent(this, forzar = true),
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
                ),
            )
            .setSilent(true)
            .setContentIntent(openAppPendingIntent())
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .build()
    }

    private fun handleEvent(evt: SseEvent) {
        // Las solicitudes sudo llegan por repository.sudoRequests (de todos los PCs).
        if (evt.type == "sudo_request") return
        // Filtro elegido por el usuario en Ajustes. Una categoría desconocida
        // (forEvent == null) nunca se silencia: ante la duda, notificamos.
        val cat = NotifCategory.forEvent(evt.type, evt.key)
        if (cat != null && cat.id in mutedNotifs) return
        val (title, body) = when (evt.type) {
            "alert" -> {
                val t = evt.title ?: "Alerta"
                val v = evt.valueStr ?: evt.value?.toString() ?: ""
                t to "${evt.key.orEmpty()} = $v"
            }
            "service_failed" -> "❌ Servicio falló" to (evt.unit ?: "")
            "session_new" -> "👤 Nueva sesión" to (evt.session ?: "")
            "boot" -> "🟢 PC iniciado" to (evt.hostname ?: "")
            "resume" -> "💤→🟢 Resume" to "gap ≈ ${evt.gapS?.toInt() ?: "?"} s"
            "calendario_recordatorio" ->
                "📅 ${evt.title ?: "Recordatorio"}" to (evt.valueStr ?: "")
            else -> return
        }
        showNotification(title, body)
    }

    private fun handleSudoRequest(req: SudoPending) {
        val command = req.command
        val prompt = req.prompt
        val timeoutS = req.timeoutS
        val notifId = sudoNotifId(req.key)

        // Encolar en el repo: AppNav observa esa cola y muestra un dialog
        // modal dentro de la app (AppNav también encola, por eso no basta con
        // el resultado de addPendingSudo). Si ya se avisó de esta solicitud (el
        // backend reenvía las pendientes al reconectar el SSE), no volver a
        // sonar ni vibrar.
        val app = applicationContext as PandaApp
        app.repository.addPendingSudo(req)
        if (!announcedSudo.add(req.key)) return
        if (announcedSudo.size > MAX_ANNOUNCED_SUDO) announcedSudo.remove(announcedSudo.first())

        // PendingIntent simple: abre MainActivity. El dialog ya está pendiente
        // en el StateFlow del repo, se mostrará al composer la UI.
        val openIntent = Intent(this, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_NEW_TASK or
                Intent.FLAG_ACTIVITY_CLEAR_TOP or
                Intent.FLAG_ACTIVITY_SINGLE_TOP
        }
        val pi = PendingIntent.getActivity(
            this, req.key.hashCode(), openIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )

        val shortDesc = when {
            command.isNotBlank() -> command.take(80)
            prompt.isNotBlank() -> prompt.take(80)
            else -> "Solicitud de elevación de privilegios"
        }
        val bigText = buildString {
            if (command.isNotBlank()) append("$ $command\n\n")
            if (prompt.isNotBlank()) append("$prompt\n\n")
            append("Timeout: ${timeoutS}s")
        }
        val notif = NotificationCompat.Builder(this, CHANNEL_SUDO)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle("🔐 Sudo en ${req.pcName} — ¿aprobar?")
            .setContentText(shortDesc)
            .setStyle(NotificationCompat.BigTextStyle().bigText(bigText))
            .setPriority(NotificationCompat.PRIORITY_MAX)
            .setCategory(NotificationCompat.CATEGORY_CALL)
            .setVisibility(NotificationCompat.VISIBILITY_PUBLIC)
            .setAutoCancel(true)
            .setOngoing(false)
            .setFullScreenIntent(pi, true)
            .setContentIntent(pi)
            .build()

        val nm = getSystemService(NotificationManager::class.java) ?: return
        nm.notify(notifId, notif)

        // En modo silencio / vibración del ringer, MagicOS (Honor/Huawei)
        // suele suprimir el canal cuando usa USAGE_NOTIFICATION_RINGTONE.
        // Disparamos vibración y ringtone manualmente para garantizar
        // atención del usuario.
        fireSudoBuzz()

        // Empujar MainActivity por si la app está cerrada (puede no funcionar
        // si Android bloquea startActivity desde background — el
        // full-screen-intent es el camino oficial).
        try {
            startActivity(openIntent)
        } catch (_: Exception) {
            // OK: la notif urgente y el full-screen intent harán el resto.
        }
    }

    private fun fireSudoBuzz() {
        // Vibración fuerte: 5 pulsos largos. Funciona en RINGER_MODE_VIBRATE
        // y en RINGER_MODE_NORMAL. En SILENT solo vibra si el sistema lo
        // permite (algunos OEM bypassean silent para vibración explícita).
        val vibrator: Vibrator? = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            (getSystemService(Context.VIBRATOR_MANAGER_SERVICE) as? VibratorManager)
                ?.defaultVibrator
        } else {
            @Suppress("DEPRECATION")
            getSystemService(Context.VIBRATOR_SERVICE) as? Vibrator
        }
        if (vibrator?.hasVibrator() == true) {
            val pattern = longArrayOf(0, 500, 250, 500, 250, 500, 250, 500, 250, 500)
            try {
                vibrator.vibrate(VibrationEffect.createWaveform(pattern, -1))
            } catch (_: Exception) {
                // ignore
            }
        }

        // Ringtone: si el ringer está en NORMAL, suena. En VIBRATE/SILENT
        // Android no lo reproduce (esto respeta la preferencia del usuario).
        // Detenemos cualquier ringtone previo antes de arrancar.
        try {
            activeSudoRingtone?.stop()
        } catch (_: Exception) { /* ignore */ }
        try {
            val rt = RingtoneManager.getRingtone(applicationContext, Tonos.sudo(this))
            rt?.audioAttributes = AudioAttributes.Builder()
                .setUsage(AudioAttributes.USAGE_NOTIFICATION_RINGTONE)
                .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
                .build()
            // El tono dura dos segundos: se repite hasta el corte de abajo.
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                rt?.isLooping = true
            }
            rt?.play()
            activeSudoRingtone = rt
            // Auto-stop por seguridad — el ringtone dura solo unos segundos.
            scope.launch {
                kotlinx.coroutines.delay(8_000)
                try { rt?.stop() } catch (_: Exception) { /* ignore */ }
                if (activeSudoRingtone === rt) activeSudoRingtone = null
            }
        } catch (_: Exception) {
            // ignore
        }
    }

    private fun showNotification(title: String, body: String) {
        val nm = getSystemService(NotificationManager::class.java) ?: return
        val notif = NotificationCompat.Builder(this, CHANNEL_ALERTS)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(NotificationCompat.BigTextStyle().bigText(body))
            .setAutoCancel(true)
            .setContentIntent(openAppPendingIntent())
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setDefaults(NotificationCompat.DEFAULT_ALL)
            .build()
        nm.notify(nextNotifId++, notif)
    }
}
