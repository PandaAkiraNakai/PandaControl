package io.github.pandaakira.apppanda.enlace

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.os.BatteryManager
import android.os.Build
import android.provider.Settings
import io.github.pandaakira.apppanda.data.Profile
import io.github.pandaakira.apppanda.data.models.EnlaceEstado
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import java.net.Inet4Address
import java.net.NetworkInterface

/**
 * Reporta a los PCs la batería del celu y sus IPs privadas (las de la Wi-Fi
 * y las del hotspot). Con eso el PC sabe si el celu está "cerca" (misma red
 * local) para el bloqueo por proximidad, y avisa la batería baja.
 */
class EstadoCelu(private val ctx: Context, private val hub: EnlaceHub) {

    private var bateria: Int? = null
    private var cargando = false
    private var ultimoEnviado: EnlaceEstado? = null
    private var ultimoEnvioMs = 0L
    private var registrado = false

    private val receptor = object : BroadcastReceiver() {
        override fun onReceive(c: Context, i: Intent) {
            val nivel = i.getIntExtra(BatteryManager.EXTRA_LEVEL, -1)
            val escala = i.getIntExtra(BatteryManager.EXTRA_SCALE, 100)
            val st = i.getIntExtra(BatteryManager.EXTRA_STATUS, -1)
            bateria = if (nivel >= 0 && escala > 0) nivel * 100 / escala else null
            cargando = st == BatteryManager.BATTERY_STATUS_CHARGING || st == BatteryManager.BATTERY_STATUS_FULL
            reportar(false)
        }
    }

    private val redCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) = reportar(true)
        override fun onLost(network: Network) = reportar(true)
        override fun onLinkPropertiesChanged(network: Network, lp: LinkProperties) = reportar(true)
    }

    fun start() {
        if (registrado) return
        registrado = true
        ctx.registerReceiver(receptor, IntentFilter(Intent.ACTION_BATTERY_CHANGED))
        runCatching {
            ctx.getSystemService(ConnectivityManager::class.java)?.registerDefaultNetworkCallback(redCallback)
        }
    }

    fun stop() {
        if (!registrado) return
        registrado = false
        runCatching { ctx.unregisterReceiver(receptor) }
        runCatching { ctx.getSystemService(ConnectivityManager::class.java)?.unregisterNetworkCallback(redCallback) }
    }

    private fun nombre(): String =
        runCatching { Settings.Global.getString(ctx.contentResolver, "device_name") }.getOrNull()
            ?.takeIf { it.isNotBlank() } ?: Build.MODEL

    /** IPv4 privadas del celu: Wi-Fi, hotspot (ap0/wlan1...), USB. Sin datos
     *  móviles ni Tailscale (100.64/10). */
    private fun ipsPrivadas(): List<String> = runCatching {
        NetworkInterface.getNetworkInterfaces().toList()
            .filter { it.isUp && !it.isLoopback }
            .filterNot { it.name.startsWith("rmnet") || it.name.startsWith("ccmni") || it.name.startsWith("tun") }
            .flatMap { it.inetAddresses.toList() }
            .filterIsInstance<Inet4Address>()
            .filter { it.isSiteLocalAddress }
            .map { it.hostAddress.orEmpty() }
            .filter { it.isNotEmpty() }
            .distinct()
    }.getOrDefault(emptyList())

    private fun armar() = EnlaceEstado(nombre(), bateria, cargando, ipsPrivadas())

    /** Manda el estado si cambió algo que importe (o si [forzar]). */
    @Synchronized
    fun reportar(forzar: Boolean) {
        val e = armar()
        val prev = ultimoEnviado
        val ahora = System.currentTimeMillis()
        val cambio = prev == null || prev.ips != e.ips || prev.charging != e.charging ||
            (prev.battery == null && e.battery != null) ||
            (e.battery != prev.battery && (ahora - ultimoEnvioMs > 60_000 ||
                (e.battery ?: 100) <= 20 || e.battery == 100))
        if (!forzar && !cambio) return
        ultimoEnviado = e
        ultimoEnvioMs = ahora
        hub.aTodosAsync { _, api -> api.enlaceEstado(e) }
    }

    /** Un PC se (re)conectó: mandarle el estado actual solo a él. */
    fun reportarA(p: Profile) {
        val e = armar()
        hub.scope.launch(Dispatchers.IO) { runCatching { hub.api(p).enlaceEstado(e) } }
    }
}
