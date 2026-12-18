package io.github.pandaakira.apppanda.enlace

import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.drawable.Icon
import android.media.MediaMetadata
import android.media.session.MediaSession
import android.media.session.PlaybackState
import io.github.pandaakira.apppanda.MainActivity
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.R
import io.github.pandaakira.apppanda.data.Profile
import io.github.pandaakira.apppanda.data.models.SseEvent
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.net.HttpURLConnection
import java.net.URL

/**
 * Lo que suena en cada PC, publicado como MediaSession del celu (con su
 * notificación multimedia). Así lo ven los controles de música del sistema y
 * el widget Música de Tríptico, igual que con KDE Connect.
 * Una sesión por PC; muestra el reproductor que está sonando (o el último).
 */
class MediaPc(private val ctx: Context, private val hub: EnlaceHub) {

    private companion object {
        const val MAX_ARTE = 5 * 1024 * 1024

        fun leerConTope(input: java.io.InputStream): ByteArray? {
            val out = java.io.ByteArrayOutputStream()
            val buf = ByteArray(32 * 1024)
            while (true) {
                val n = input.read(buf)
                if (n < 0) break
                out.write(buf, 0, n)
                if (out.size() > MAX_ARTE) return null
            }
            return out.toByteArray()
        }
    }

    private class Estado(
        val player: String,
        val status: String,
        val title: String,
        val artist: String,
        val album: String,
        val artUrl: String,
        val lengthMs: Long,
        val visto: Long,
    )

    private class SesionPc(
        val profile: Profile,
        val session: MediaSession,
        val players: MutableMap<String, Estado> = mutableMapOf(),
        var actual: String? = null,
        var arteUrl: String? = null,
        var arte: Bitmap? = null,
    )

    private val sesiones = mutableMapOf<String, SesionPc>()

    /** Siempre en el hilo principal. */
    fun actualizar(p: Profile, evt: SseEvent) {
        val player = evt.player ?: return
        val s = sesiones.getOrPut(p.id) { nuevaSesion(p) }
        val st = evt.status.orEmpty()
        // Sin título no hay nada que mostrar (p. ej. un reproductor vacío).
        if (st == "Closed" || st == "Stopped" || st.isEmpty() || evt.title.isNullOrBlank()) {
            s.players.remove(player)
        } else {
            s.players[player] = Estado(
                player, st, evt.title.orEmpty(), evt.artist.orEmpty(), evt.album.orEmpty(),
                evt.artUrl.orEmpty(), evt.lengthMs ?: 0, System.currentTimeMillis(),
            )
        }
        // El que suena manda; si ninguno suena, el último que cambió.
        val elegido = s.players.values.filter { it.status == "Playing" }.maxByOrNull { it.visto }
            ?: s.players.values.maxByOrNull { it.visto }
        if (elegido == null) {
            s.session.isActive = false
            s.actual = null
            cancelar(p)
            return
        }
        s.actual = elegido.player
        publicar(s, elegido)
        if (elegido.artUrl != s.arteUrl) {
            s.arteUrl = elegido.artUrl
            s.arte = null
            if (elegido.artUrl.isNotBlank()) cargarArte(s, elegido)
        }
    }

    private fun nuevaSesion(p: Profile): SesionPc {
        val session = MediaSession(ctx, "panda-pc-${p.id}")
        val sp = SesionPc(p, session)
        session.setCallback(object : MediaSession.Callback() {
            override fun onPlay() = accion(sp, "play-pause")
            override fun onPause() = accion(sp, "play-pause")
            override fun onSkipToNext() = accion(sp, "next")
            override fun onSkipToPrevious() = accion(sp, "previous")
        })
        return sp
    }

    private fun accion(s: SesionPc, act: String) {
        val player = s.actual ?: return
        hub.scope.launch(Dispatchers.IO) { runCatching { hub.api(s.profile).mediaAction(player, act) } }
    }

    /** La acción que llega desde los botones de la notificación. */
    fun accionDesdeNotif(profileId: String, act: String) {
        sesiones[profileId]?.let { accion(it, act) }
    }

    private fun publicar(s: SesionPc, e: Estado) {
        val md = MediaMetadata.Builder()
            .putString(MediaMetadata.METADATA_KEY_TITLE, e.title.ifBlank { e.player })
            .putString(MediaMetadata.METADATA_KEY_ARTIST, e.artist)
            .putString(MediaMetadata.METADATA_KEY_ALBUM, e.album)
            .putLong(MediaMetadata.METADATA_KEY_DURATION, e.lengthMs)
        s.arte?.let { md.putBitmap(MediaMetadata.METADATA_KEY_ALBUM_ART, it) }
        s.session.setMetadata(md.build())
        val sonando = e.status == "Playing"
        s.session.setPlaybackState(
            PlaybackState.Builder()
                .setActions(
                    PlaybackState.ACTION_PLAY or PlaybackState.ACTION_PAUSE or
                        PlaybackState.ACTION_PLAY_PAUSE or PlaybackState.ACTION_SKIP_TO_NEXT or
                        PlaybackState.ACTION_SKIP_TO_PREVIOUS,
                )
                .setState(
                    if (sonando) PlaybackState.STATE_PLAYING else PlaybackState.STATE_PAUSED,
                    PlaybackState.PLAYBACK_POSITION_UNKNOWN, if (sonando) 1f else 0f,
                )
                .build(),
        )
        s.session.isActive = true
        notificar(s, e, sonando)
    }

    private fun pi(s: SesionPc, act: String, req: Int): PendingIntent =
        PendingIntent.getBroadcast(
            ctx, req,
            Intent(ctx, AccionReceiver::class.java)
                .putExtra("perfil", s.profile.id).putExtra("accion", act),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )

    private fun notifId(p: Profile) = 50_000 + (p.id.hashCode() and 0x3ff)

    private fun notificar(s: SesionPc, e: Estado, sonando: Boolean) {
        val pc = s.profile.name.ifBlank { "PC" }
        val base = (s.profile.id.hashCode() and 0xff) * 4
        val abrir = PendingIntent.getActivity(
            ctx, base + 3, Intent(ctx, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val ic = Icon.createWithResource(ctx, R.mipmap.ic_launcher)
        val n = Notification.Builder(ctx, EnlaceServicio.CH_MEDIA)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle(e.title.ifBlank { e.player })
            .setContentText(listOf(e.artist, pc).filter { it.isNotBlank() }.joinToString(" · "))
            .setSubText(pc)
            .setLargeIcon(s.arte)
            .setContentIntent(abrir)
            .setOngoing(sonando)
            .setShowWhen(false)
            .setVisibility(Notification.VISIBILITY_PUBLIC)
            .addAction(Notification.Action.Builder(ic, "Anterior", pi(s, "previous", base)).build())
            .addAction(
                Notification.Action.Builder(ic, if (sonando) "Pausa" else "Reproducir", pi(s, "play-pause", base + 1))
                    .build(),
            )
            .addAction(Notification.Action.Builder(ic, "Siguiente", pi(s, "next", base + 2)).build())
            .setStyle(
                Notification.MediaStyle()
                    .setMediaSession(s.session.sessionToken)
                    .setShowActionsInCompactView(0, 1, 2),
            )
            .build()
        ctx.getSystemService(NotificationManager::class.java)?.notify(notifId(s.profile), n)
    }

    private fun cancelar(p: Profile) {
        ctx.getSystemService(NotificationManager::class.java)?.cancel(notifId(p))
    }

    private fun cargarArte(s: SesionPc, e: Estado) {
        val url = e.artUrl
        hub.scope.launch(Dispatchers.IO) {
            val bytes = runCatching {
                when {
                    // Solo https y con tope: la URL la decide el PC (o lo que
                    // suena en él) y el celu no debe bajar cualquier cosa.
                    url.startsWith("https://") -> {
                        val c = URL(url).openConnection() as HttpURLConnection
                        c.connectTimeout = 8_000
                        c.readTimeout = 8_000
                        c.instanceFollowRedirects = false
                        if (c.contentLengthLong > MAX_ARTE) null
                        else c.inputStream.use { leerConTope(it) }
                    }
                    url.startsWith("file://") -> hub.api(s.profile).enlaceArte(e.player)
                        ?.takeIf { it.size <= MAX_ARTE }
                    else -> null
                }
            }.getOrNull() ?: return@launch
            val bmp = runCatching {
                val opts = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size, opts)
                var sample = 1
                while (opts.outWidth / sample > 512 || opts.outHeight / sample > 512) sample *= 2
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inSampleSize = sample })
            }.getOrNull() ?: return@launch
            withContext(Dispatchers.Main) {
                if (s.arteUrl != url) return@withContext
                s.arte = bmp
                val actual = s.players[s.actual ?: return@withContext] ?: return@withContext
                publicar(s, actual)
            }
        }
    }

    /** El PC se desconectó o se reconectó: sus reproductores ya no valen
     *  (el replay del hello trae los vigentes). Siempre en el hilo principal. */
    fun limpiar(profileId: String) {
        val s = sesiones.remove(profileId) ?: return
        s.session.isActive = false
        s.session.release()
        cancelar(s.profile)
    }

    fun liberar() {
        sesiones.values.forEach {
            it.session.release()
            cancelar(it.profile)
        }
        sesiones.clear()
    }

    /** Botones de la notificación multimedia. */
    class AccionReceiver : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            val perfil = intent.getStringExtra("perfil") ?: return
            val act = intent.getStringExtra("accion") ?: return
            val app = context.applicationContext as PandaApp
            app.enlaceServicio?.mediaAccion(perfil, act)
        }
    }
}
