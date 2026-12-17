package io.github.pandaakira.apppanda.enlace

import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.OpenableColumns
import android.widget.Toast
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.data.PandaApi
import io.github.pandaakira.apppanda.data.Profile
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * Destino "Panda Control" del menú Compartir: manda archivos a Descargas del
 * PC, abre enlaces en su navegador y pone otros textos en su portapapeles.
 * Con más de un PC pregunta a cuál (o a todos).
 */
class CompartirActivity : Activity() {

    private val app get() = application as PandaApp
    private var dialogo: AlertDialog? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val uris = urisDe(intent)
        val texto = intent.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString()?.trim().orEmpty()
        if (uris.isEmpty() && texto.isEmpty()) {
            Toast.makeText(this, "Nada para enviar", Toast.LENGTH_SHORT).show()
            finish()
            return
        }
        app.appScope.launch(Dispatchers.Main) {
            val pcs = app.enlace.perfiles()
            when {
                pcs.isEmpty() -> {
                    Toast.makeText(this@CompartirActivity, "No hay PCs configurados en Panda Control", Toast.LENGTH_LONG).show()
                    finish()
                }
                pcs.size == 1 -> enviar(pcs, uris, texto)
                else -> elegir(pcs, uris, texto)
            }
        }
    }

    @Suppress("DEPRECATION")
    private fun urisDe(i: Intent): List<Uri> = when (i.action) {
        Intent.ACTION_SEND -> listOfNotNull(
            if (Build.VERSION.SDK_INT >= 33) i.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java)
            else i.getParcelableExtra(Intent.EXTRA_STREAM),
        )
        Intent.ACTION_SEND_MULTIPLE ->
            (if (Build.VERSION.SDK_INT >= 33) i.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri::class.java)
            else i.getParcelableArrayListExtra(Intent.EXTRA_STREAM)).orEmpty()
        else -> emptyList()
    }

    private fun elegir(pcs: List<Profile>, uris: List<Uri>, texto: String) {
        val nombres = pcs.map { it.name.ifBlank { it.baseUrl } } + "Todos"
        dialogo = AlertDialog.Builder(this)
            .setTitle("Enviar a…")
            .setItems(nombres.toTypedArray()) { _, i ->
                enviar(if (i == pcs.size) pcs else listOf(pcs[i]), uris, texto)
            }
            .setOnCancelListener { finish() }
            .show()
    }

    private fun enviar(pcs: List<Profile>, uris: List<Uri>, texto: String) {
        val destino = if (pcs.size == 1) pcs[0].name.ifBlank { "el PC" } else "tus PCs"
        dialogo = AlertDialog.Builder(this)
            .setTitle("Enviando a $destino…")
            .setMessage(if (uris.isNotEmpty()) "${uris.size} archivo(s)" else texto.take(120))
            .setCancelable(false)
            .show()
        // La actividad sigue viva hasta terminar: el permiso de lectura de los
        // archivos compartidos dura lo que dura ella.
        app.appScope.launch(Dispatchers.IO) {
            var ok = 0
            var total = 0
            for (p in pcs) {
                val api = app.enlace.api(p)
                if (uris.isNotEmpty()) {
                    for (u in uris) {
                        total++
                        if (subir(api, u)) ok++
                    }
                } else {
                    total++
                    val esUrl = Regex("^https?://\\S+$").matches(texto)
                    val r = runCatching {
                        if (esUrl) api.enlaceAbrir(texto) else api.enlacePortapapeles(texto)
                    }.getOrDefault(false)
                    if (r) ok++
                }
            }
            withContext(Dispatchers.Main) {
                val msg = when {
                    ok == total && uris.isNotEmpty() -> "Enviado a $destino (Descargas)"
                    ok == total && Regex("^https?://\\S+$").matches(texto) -> "Abierto en $destino"
                    ok == total -> "Copiado en el portapapeles de $destino"
                    ok == 0 -> "No se pudo enviar a $destino"
                    else -> "Enviado $ok de $total"
                }
                Toast.makeText(this@CompartirActivity, msg, Toast.LENGTH_LONG).show()
                dialogo?.dismiss()
                finish()
            }
        }
    }

    private suspend fun subir(api: PandaApi, u: Uri): Boolean {
        val cr = contentResolver
        var nombre = "archivo"
        var largo = -1L
        runCatching {
            cr.query(u, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { c ->
                if (c.moveToFirst()) {
                    c.getString(0)?.let { nombre = it }
                    if (!c.isNull(1)) largo = c.getLong(1)
                }
            }
        }
        if (largo < 0) {
            largo = runCatching { cr.openAssetFileDescriptor(u, "r")?.use { it.length } ?: -1L }.getOrDefault(-1L)
        }
        if (largo <= 0) return false
        return runCatching {
            api.enlaceSubir(nombre, largo) { cr.openInputStream(u) ?: error("no se pudo abrir") }.result == "ok"
        }.getOrDefault(false)
    }

    override fun onDestroy() {
        dialogo?.dismiss()
        super.onDestroy()
    }
}
