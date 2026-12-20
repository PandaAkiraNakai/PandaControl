package io.github.pandaakira.apppanda.service

import android.app.NotificationManager
import android.content.Context
import android.net.Uri
import io.github.pandaakira.apppanda.R

/**
 * Tonos propios de las notificaciones: melodías originales al estilo del chip
 * de sonido de la Game Boy, para que hagan juego con el tema Pokédex. Se
 * generan con `android/tools/tonos.py`.
 */
object Tonos {
    /** Avisos de los PCs y alertas: arpegio corto. */
    fun aviso(ctx: Context): Uri = uri(ctx, R.raw.tono_aviso)

    /** Pedidos de sudo: llamada más larga e insistente. */
    fun sudo(ctx: Context): Uri = uri(ctx, R.raw.tono_sudo)

    // Se referencia por R.raw (y no por nombre) para que el reductor de
    // recursos del build de release no descarte los archivos.
    private fun uri(ctx: Context, resId: Int): Uri =
        Uri.parse("android.resource://${ctx.packageName}/$resId")

    /**
     * Android no deja cambiar el sonido de un canal ya creado: los canales con
     * tono propio llevan un id nuevo y los anteriores se borran, o quedarían
     * duplicados en los ajustes del sistema.
     */
    fun borrarCanalesViejos(nm: NotificationManager) {
        listOf("panda-alerts", "panda-sudo-urgent", "panda-avisos").forEach {
            runCatching { nm.deleteNotificationChannel(it) }
        }
    }
}
