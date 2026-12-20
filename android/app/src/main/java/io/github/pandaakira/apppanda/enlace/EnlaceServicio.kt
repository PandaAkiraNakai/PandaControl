package io.github.pandaakira.apppanda.enlace

import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.media.AudioAttributes
import android.media.RingtoneManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.PersistableBundle
import androidx.core.app.NotificationCompat
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.R
import io.github.pandaakira.apppanda.data.Profile
import io.github.pandaakira.apppanda.data.ProfileEvent
import io.github.pandaakira.apppanda.data.DESCONECTADO
import io.github.pandaakira.apppanda.data.models.SseEvent
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch

/**
 * Parte del Enlace que vive dentro de AlertsService (el ForegroundService que
 * mantiene el SSE): atiende los eventos de los PCs y arranca los vigías del
 * celu (batería y red, llamadas, portapapeles).
 */
class EnlaceServicio(private val ctx: Context, private val scope: CoroutineScope) {

    companion object {
        const val CH_AVISOS = "panda-avisos-retro"
        const val CH_ARCHIVOS = "panda-archivos"
        const val CH_SONAR = "panda-sonar"
        const val CH_MEDIA = "panda-media"
        private const val AVISO_BASE = 20_000

        fun crearCanales(ctx: Context) {
            val nm = ctx.getSystemService(NotificationManager::class.java) ?: return
            io.github.pandaakira.apppanda.service.Tonos.borrarCanalesViejos(nm)
            nm.createNotificationChannel(
                NotificationChannel(CH_AVISOS, "Avisos de tus PCs", NotificationManager.IMPORTANCE_HIGH).apply {
                    description = "Mensajes que mandan los PCs con 'avisar' o 'panda avisar'."
                    setSound(
                        io.github.pandaakira.apppanda.service.Tonos.aviso(ctx),
                        AudioAttributes.Builder()
                            .setUsage(AudioAttributes.USAGE_NOTIFICATION)
                            .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
                            .build(),
                    )
                },
            )
            nm.createNotificationChannel(
                NotificationChannel(CH_ARCHIVOS, "Archivos recibidos", NotificationManager.IMPORTANCE_DEFAULT)
                    .apply { description = "Archivos que mandan los PCs con 'panda enviar'." },
            )
            nm.createNotificationChannel(
                NotificationChannel(CH_SONAR, "Buscar el celu", NotificationManager.IMPORTANCE_HIGH).apply {
                    description = "Alarma cuando un PC hace sonar el celu."
                    setSound(
                        RingtoneManager.getDefaultUri(RingtoneManager.TYPE_ALARM),
                        AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_ALARM).build(),
                    )
                },
            )
            nm.createNotificationChannel(
                NotificationChannel(CH_MEDIA, "Música de tus PCs", NotificationManager.IMPORTANCE_LOW)
                    .apply { description = "Controles de lo que suena en los PCs."; setShowBadge(false) },
            )
        }
    }

    private val app = ctx.applicationContext as PandaApp
    private val hub = app.enlace
    private val avisosVistos = LinkedHashSet<String>()
    private val main = Handler(Looper.getMainLooper())

    private val estado = EstadoCelu(ctx, hub)
    private val llamadas = LlamadaVigia(ctx, app)
    private val clipVigia = PortapapelesVigia(ctx, app)
    private val media = MediaPc(ctx, hub)
    private val baliza = BalizaBle(ctx, hub)

    /** Tras stop() no se atiende nada más (eventos en cola, vigías). */
    @Volatile private var detenido = false

    fun start() {
        crearCanales(ctx)
        estado.start()
        llamadas.start()
        clipVigia.start()
        baliza.start()
    }

    /** Vuelve a leer los ajustes y permisos de los vigías (desde Ajustes). */
    fun reiniciarVigias() = main.post {
        if (detenido) return@post
        llamadas.stop()
        clipVigia.stop()
        llamadas.start()
        clipVigia.start()
    }

    fun stop() {
        detenido = true
        baliza.stop()
        estado.stop()
        llamadas.stop()
        clipVigia.stop()
        media.liberar()
    }

    /** Botones de la notificación multimedia de un PC. */
    fun mediaAccion(profileId: String, act: String) = main.post { media.accionDesdeNotif(profileId, act) }

    fun manejar(pe: ProfileEvent) {
        if (detenido) return
        val (p, evt) = pe
        when (evt.type) {
            "hello" -> {
                estado.reportarA(p)
                baliza.pedirClave(p)
                // Llamada en curso: que el PC (recién reconectado) lo sepa.
                llamadas.reportarA(p)
                // El replay que sigue al hello trae los reproductores vigentes.
                main.post { if (!detenido) media.limpiar(p.id) }
            }
            DESCONECTADO -> main.post { if (!detenido) media.limpiar(p.id) }
            "aviso" -> aviso(p, evt)
            "portapapeles" -> portapapeles(p, evt)
            "archivo" -> scope.launch(Dispatchers.IO) { Descargas.bajar(ctx, hub, p, evt) }
            "sonar" -> main.post { Buscador.sonar(ctx, nombrePc(p, evt)) }
            "media_estado" -> main.post { if (!detenido) media.actualizar(p, evt) }
        }
    }

    private fun nombrePc(p: Profile, evt: SseEvent) = p.name.ifBlank { evt.hostname ?: "PC" }

    private fun aviso(p: Profile, evt: SseEvent) {
        val id = evt.id ?: return
        val clave = "${p.id}/$id"
        val nuevo = synchronized(avisosVistos) {
            val n = avisosVistos.add(clave)
            if (avisosVistos.size > 500) avisosVistos.remove(avisosVistos.first())
            n
        }
        if (nuevo) {
            val titulo = evt.title?.takeIf { it.isNotBlank() } ?: nombrePc(p, evt)
            val texto = evt.body.orEmpty()
            val n = NotificationCompat.Builder(ctx, CH_AVISOS)
                .setSmallIcon(R.mipmap.ic_launcher)
                .setContentTitle(titulo)
                .setContentText(texto)
                .setSubText(nombrePc(p, evt))
                .setStyle(NotificationCompat.BigTextStyle().bigText(texto))
                .setAutoCancel(true)
                .setPriority(NotificationCompat.PRIORITY_HIGH)
                .setWhen((evt.ts.takeIf { it > 0 } ?: (System.currentTimeMillis() / 1000)) * 1000)
                .setShowWhen(true)
                .build()
            ctx.getSystemService(NotificationManager::class.java)
                ?.notify(AVISO_BASE + (clave.hashCode() and 0x3fff), n)
        }
        // El ack va siempre (también si ya se había mostrado: el PC lo reenvió
        // porque no le llegó el ack anterior).
        scope.launch(Dispatchers.IO) { runCatching { hub.api(p).enlaceAck(id) } }
    }

    private fun portapapeles(p: Profile, evt: SseEvent) {
        val texto = evt.text ?: return
        if (texto.isEmpty()) return
        hub.ultimoClipRemoto = texto
        main.post {
            runCatching {
                val cm = ctx.getSystemService(ClipboardManager::class.java)
                val clip = ClipData.newPlainText("Panda Control", texto)
                // Que Android no muestre la vista previa del texto en el aviso
                // del sistema "Copiado" si es largo; no lo marca como secreto.
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    clip.description.extras = PersistableBundle().apply {
                        putBoolean("android.content.extra.IS_REMOTE_DEVICE", true)
                    }
                }
                cm?.setPrimaryClip(clip)
            }
        }
        // Reenviar a los otros PCs: así la torre y la laptop comparten
        // portapapeles a través del celu.
        hub.aTodosAsync(excepto = p.id) { _, api -> api.enlacePortapapeles(texto) }
    }
}
