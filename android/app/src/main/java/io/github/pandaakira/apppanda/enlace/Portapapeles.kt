package io.github.pandaakira.apppanda.enlace

import android.Manifest
import android.app.Activity
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.view.WindowManager
import androidx.core.content.ContextCompat
import io.github.pandaakira.apppanda.PandaApp
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/**
 * Portapapeles celu → PC automático.
 *
 * Desde Android 10 una app en segundo plano no puede leer el portapapeles.
 * Mismo truco que KDE Connect: con READ_LOGS (se da por adb) se lee el
 * logcat de ClipboardService; cada vez que alguien copia, el sistema anota
 * "Denying clipboard access to <este paquete>" porque la app escucha cambios
 * del portapapeles sin tener foco. Al verlo se abre un instante una
 * actividad invisible que, ya con foco, lee el texto y lo manda a los PCs.
 * Para abrir esa actividad desde segundo plano hace falta además
 * SYSTEM_ALERT_WINDOW (appops, también por adb).
 */
class PortapapelesVigia(private val ctx: Context, private val app: PandaApp) {

    @Volatile private var hilo: Thread? = null
    @Volatile private var proceso: Process? = null
    private var listener: ClipboardManager.OnPrimaryClipChangedListener? = null

    companion object {
        fun tieneReadLogs(ctx: Context) =
            ContextCompat.checkSelfPermission(ctx, Manifest.permission.READ_LOGS) ==
                PackageManager.PERMISSION_GRANTED

        fun tieneOverlay(ctx: Context) = Settings.canDrawOverlays(ctx)

        fun listo(ctx: Context) = tieneReadLogs(ctx) && tieneOverlay(ctx)
    }

    fun start() {
        if (hilo != null || Build.VERSION.SDK_INT < Build.VERSION_CODES.Q || !listo(ctx)) return
        if (!runBlocking { app.settings.enlaceClipAuto.first() }) return
        val cm = ctx.getSystemService(ClipboardManager::class.java) ?: return
        // El listener casi nunca se llama en segundo plano, pero tenerlo
        // registrado es lo que hace que ClipboardService escriba la línea.
        val l = ClipboardManager.OnPrimaryClipChangedListener { lanzarLectura() }
        cm.addPrimaryClipChangedListener(l)
        listener = l
        val t = Thread({ leerLogcat() }, "panda-clip-logcat").apply { isDaemon = true }
        hilo = t
        t.start()
    }

    fun stop() {
        listener?.let { ctx.getSystemService(ClipboardManager::class.java)?.removePrimaryClipChangedListener(it) }
        listener = null
        hilo = null
        proceso?.destroy()
        proceso = null
    }

    private var ultimoLanzamiento = 0L

    private fun lanzarLectura() {
        val ahora = System.currentTimeMillis()
        if (ahora - ultimoLanzamiento < 800) return
        ultimoLanzamiento = ahora
        runCatching {
            ctx.startActivity(PortapapelesActivity.intent(ctx))
        }
    }

    private fun leerLogcat() {
        val pkg = ctx.packageName
        while (hilo === Thread.currentThread()) {
            val desde = SimpleDateFormat("yyyy-MM-dd HH:mm:ss.SSS", Locale.US).format(Date())
            val p = runCatching {
                Runtime.getRuntime().exec(arrayOf("logcat", "-v", "uid", "-T", desde, "ClipboardService:E", "*:S"))
            }.getOrNull() ?: return
            proceso = p
            runCatching {
                p.inputStream.bufferedReader().useLines { lines ->
                    for (line in lines) {
                        if (hilo !== Thread.currentThread()) break
                        // Con -v uid el tercer campo es el UID de quien escribió
                        // la línea: solo vale la de system_server (1000); otra
                        // app podría escribir el mismo texto en logcat.
                        val uid = line.trim().split(Regex("\\s+")).getOrNull(2)
                        if ((uid == "1000" || uid == "system") && line.contains("Denying clipboard access to $pkg")) {
                            lanzarLectura()
                        }
                    }
                }
            }
            p.destroy()
            if (hilo === Thread.currentThread()) Thread.sleep(2_000)
        }
    }
}

/**
 * Actividad invisible: al recibir el foco lee el portapapeles, lo manda a los
 * PCs y se cierra. La usan el vigía automático, el atajo de Ajustes rápidos y
 * la acción "Enviar portapapeles" de la notificación.
 */
class PortapapelesActivity : Activity() {

    companion object {
        const val EXTRA_FORZAR = "forzar"

        fun intent(ctx: Context, forzar: Boolean = false) =
            Intent(ctx, PortapapelesActivity::class.java)
                .putExtra(EXTRA_FORZAR, forzar)
                .addFlags(
                    Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_NO_ANIMATION or
                        Intent.FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS or Intent.FLAG_ACTIVITY_MULTIPLE_TASK,
                )
    }

    private var leido = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val lp = window.attributes
        lp.width = 1
        lp.height = 1
        lp.dimAmount = 0f
        window.attributes = lp
        window.addFlags(WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL)
        // Por si nunca llega el foco (otra ventana encima): no quedarse colgada.
        window.decorView.postDelayed({ if (!isFinishing) finish() }, 1_500)
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (!hasFocus || leido) return
        leido = true
        val forzar = intent.getBooleanExtra(EXTRA_FORZAR, false)
        val texto = runCatching {
            val cm = getSystemService(ClipboardManager::class.java)
            val clip = cm?.primaryClip
            val sensible = Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
                clip?.description?.extras?.getBoolean("android.content.extra.IS_SENSITIVE") == true
            if (sensible) null
            else clip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(this)?.toString()
        }.getOrNull()
        if (!texto.isNullOrEmpty()) {
            (application as PandaApp).enlace.mandarPortapapeles(texto, forzar)
            if (forzar) {
                android.widget.Toast.makeText(this, "Portapapeles enviado a tus PCs", android.widget.Toast.LENGTH_SHORT).show()
            }
        }
        finish()
        @Suppress("DEPRECATION")
        overridePendingTransition(0, 0)
    }
}
