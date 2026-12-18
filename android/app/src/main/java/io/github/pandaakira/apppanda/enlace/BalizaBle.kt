package io.github.pandaakira.apppanda.enlace

import android.Manifest
import android.annotation.SuppressLint
import android.bluetooth.BluetoothManager
import android.bluetooth.le.AdvertiseCallback
import android.bluetooth.le.AdvertiseData
import android.bluetooth.le.AdvertiseSettings
import android.bluetooth.le.BluetoothLeAdvertiser
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.ParcelUuid
import android.util.Log
import androidx.core.content.ContextCompat
import io.github.pandaakira.apppanda.data.Profile
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import java.nio.ByteBuffer
import java.util.UUID
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

/**
 * Baliza Bluetooth (BLE) para la proximidad: el PC la escucha y sabe que el
 * celu está cerca aunque no haya Wi-Fi. Emite service data bajo [UUID_PANDA]
 * con 8 bytes de HMAC-SHA256(clave, minuto Unix) que cambian cada minuto; la
 * clave la entrega el PC (GET /api/v1/enlace/ble). Modo de bajo consumo,
 * no conectable y sin nombre del equipo.
 */
class BalizaBle(private val ctx: Context, private val hub: EnlaceHub) {

    companion object {
        private const val TAG = "PandaBaliza"
        val UUID_PANDA: UUID = UUID.fromString("8a1f0f3c-5d6e-4b2a-9c7d-50616e646121")

        fun codigo(clave: ByteArray, minuto: Long): ByteArray {
            val mac = Mac.getInstance("HmacSHA256")
            mac.init(SecretKeySpec(clave, "HmacSHA256"))
            return mac.doFinal(ByteBuffer.allocate(8).putLong(minuto).array()).copyOf(8)
        }

        fun permitido(ctx: Context): Boolean =
            Build.VERSION.SDK_INT < Build.VERSION_CODES.S ||
                ContextCompat.checkSelfPermission(ctx, Manifest.permission.BLUETOOTH_ADVERTISE) ==
                PackageManager.PERMISSION_GRANTED
    }

    private val main = Handler(Looper.getMainLooper())
    @Volatile private var clave: ByteArray? = null
    private var advertiser: BluetoothLeAdvertiser? = null
    private var emitiendo = false
    private var activo = false

    private val callback = object : AdvertiseCallback() {
        override fun onStartFailure(errorCode: Int) {
            Log.w(TAG, "no se pudo emitir la baliza: $errorCode")
            emitiendo = false
        }
    }

    private val tic = object : Runnable {
        override fun run() {
            if (!activo) return
            emitir()
            // Al inicio del próximo minuto, con el código nuevo.
            val ahora = System.currentTimeMillis()
            main.postDelayed(this, 60_000 - (ahora % 60_000) + 500)
        }
    }

    fun start() {
        if (activo) return
        activo = true
        main.post(tic)
    }

    fun stop() {
        activo = false
        main.removeCallbacks(tic)
        detener()
    }

    /** Un PC se (re)conectó: pedirle la clave si aún no la tenemos. */
    fun pedirClave(p: Profile) {
        if (clave != null) return
        hub.scope.launch(Dispatchers.IO) {
            val k = runCatching { hub.api(p).enlaceClaveBle() }.getOrNull() ?: return@launch
            clave = k
            main.post { if (activo) emitir() }
        }
    }

    @SuppressLint("MissingPermission")
    private fun detener() {
        if (!emitiendo) return
        runCatching { advertiser?.stopAdvertising(callback) }
        emitiendo = false
    }

    @SuppressLint("MissingPermission")
    private fun emitir() {
        val k = clave ?: return
        if (!permitido(ctx)) return
        val bt = ctx.getSystemService(BluetoothManager::class.java)?.adapter ?: return
        if (!bt.isEnabled) {
            detener()
            return
        }
        val adv = bt.bluetoothLeAdvertiser ?: return
        advertiser = adv
        detener()
        val settings = AdvertiseSettings.Builder()
            .setAdvertiseMode(AdvertiseSettings.ADVERTISE_MODE_LOW_POWER)
            .setTxPowerLevel(AdvertiseSettings.ADVERTISE_TX_POWER_MEDIUM)
            .setConnectable(false)
            .setTimeout(0)
            .build()
        val data = AdvertiseData.Builder()
            .setIncludeDeviceName(false)
            .setIncludeTxPowerLevel(false)
            .addServiceData(ParcelUuid(UUID_PANDA), codigo(k, System.currentTimeMillis() / 60_000))
            .build()
        runCatching {
            adv.startAdvertising(settings, data, callback)
            emitiendo = true
        }.onFailure { Log.w(TAG, "startAdvertising: ${it.message}") }
    }
}
