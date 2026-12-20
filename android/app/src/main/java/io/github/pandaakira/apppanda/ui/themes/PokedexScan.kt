package io.github.pandaakira.apppanda.ui.themes

import android.provider.Settings
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameMillis
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PointMode
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlin.math.abs
import kotlin.math.sin

/** Pausa entre cuadros de los fondos animados: unos 30 por segundo. Son
 *  movimientos lentos; dibujarlos a 60 o 120 Hz solo gastaba batería. */
internal const val BACKGROUND_FRAME_GAP_MS = 24L

/** `false` si el usuario quitó las animaciones del sistema (Accesibilidad u
 *  Opciones de desarrollador): los fondos quedan quietos. */
@Composable
internal fun rememberMotionEnabled(): Boolean {
    val resolver = LocalContext.current.contentResolver
    return remember {
        Settings.Global.getFloat(resolver, Settings.Global.ANIMATOR_DURATION_SCALE, 1f) != 0f
    }
}

/**
 * Pantalla de la Pokédex de la primera generación del anime: una matriz de
 * puntos de LCD verde que se enciende al paso de una línea de escaneo, las
 * franjas horizontales del cristal, y las luces del frente del aparato (la
 * lámpara azul grande y los tres pilotos rojo/amarillo/verde) parpadeando cada
 * una a su ritmo.
 *
 * Rendimiento: el fondo va detrás de TODA la app, así que se dibuja en capas
 * propias (`graphicsLayer`). Sin eso, cada cuadro de la animación obligaba a
 * volver a registrar el dibujo de la pantalla completa que tiene encima. Lo
 * que no cambia (matriz base y franjas del cristal) se calcula una vez y vive
 * en una capa estática; lo animado se dibuja aparte, por lotes y a 30 cuadros
 * por segundo.
 */
@Composable
fun PokedexScan(
    screen: Color,
    lamp: Color,
    red: Color,
    yellow: Color,
    modifier: Modifier = Modifier,
) {
    val density = LocalDensity.current
    val cell = with(density) { 18.dp.toPx() }
    val dotR = with(density) { 1.2.dp.toPx() }
    val lineGap = with(density) { 4.dp.toPx() }
    val lampR = with(density) { 26.dp.toPx() }
    val lampX = with(density) { 56.dp.toPx() }
    val lampY = with(density) { 92.dp.toPx() }
    val pilotR = with(density) { 5.dp.toPx() }
    val pilotGap = with(density) { 16.dp.toPx() }

    val motion = rememberMotionEnabled()
    var tick by remember { mutableLongStateOf(0L) }
    LaunchedEffect(motion) {
        if (!motion) return@LaunchedEffect
        while (true) {
            withFrameMillis { tick = it }
            delay(BACKGROUND_FRAME_GAP_MS)
        }
    }
    val period = 5.4f

    Box(modifier) {
        // Capa animada de fondo: la banda de escaneo y el brillo de la matriz.
        Canvas(
            Modifier.fillMaxSize().graphicsLayer().drawWithCache {
                val rows = (size.height / cell).toInt()
                val cols = (size.width / cell).toInt()
                // Una fila de puntos por lote: se dibuja con una sola llamada.
                val rowPoints = List(rows + 1) { r ->
                    List(cols + 1) { c -> Offset(c * cell, r * cell) }
                }
                onDrawBehind {
                    val t = tick / 1000f  // leer el estado: redibuja cada cuadro
                    if (size.width <= 0f || size.height <= 0f) return@onDrawBehind
                    val scanY = size.height * ((t % period) / period)
                    val bandH = size.height * 0.26f
                    drawRect(
                        brush = Brush.verticalGradient(
                            colors = listOf(
                                Color.Transparent,
                                screen.copy(alpha = 0.06f),
                                screen.copy(alpha = 0.13f),
                                Color.Transparent,
                            ),
                            startY = scanY - bandH,
                            endY = scanY + bandH * 0.12f,
                        ),
                        topLeft = Offset(0f, scanY - bandH),
                        size = Size(size.width, bandH * 1.12f),
                    )
                    drawLine(
                        color = screen.copy(alpha = 0.35f),
                        start = Offset(0f, scanY),
                        end = Offset(size.width, scanY),
                        strokeWidth = 1.5f,
                    )
                    // Solo las filas cercanas al escaneo llevan brillo extra.
                    rowPoints.forEachIndexed { r, points ->
                        val d = abs(r * cell - scanY)
                        if (d < bandH) {
                            drawPoints(
                                points = points,
                                pointMode = PointMode.Points,
                                color = screen.copy(alpha = (1f - d / bandH) * 0.30f),
                                strokeWidth = dotR * 2,
                                cap = StrokeCap.Round,
                            )
                        }
                    }
                }
            },
        ) {}

        // Capa estática: matriz de puntos base y franjas del cristal. No lee
        // el reloj, así que se registra una vez y se reutiliza.
        Canvas(
            Modifier.fillMaxSize().graphicsLayer().drawWithCache {
                val rows = (size.height / cell).toInt()
                val cols = (size.width / cell).toInt()
                val dots = ArrayList<Offset>((rows + 1) * (cols + 1))
                for (r in 0..rows) for (c in 0..cols) dots += Offset(c * cell, r * cell)
                val glass = ArrayList<Offset>()
                var y = 0f
                while (y < size.height) {
                    glass += Offset(0f, y)
                    glass += Offset(size.width, y)
                    y += lineGap
                }
                onDrawBehind {
                    drawPoints(
                        points = dots,
                        pointMode = PointMode.Points,
                        color = screen.copy(alpha = 0.045f),
                        strokeWidth = dotR * 2,
                        cap = StrokeCap.Round,
                    )
                    drawPoints(
                        points = glass,
                        pointMode = PointMode.Lines,
                        color = Color.Black.copy(alpha = 0.14f),
                        strokeWidth = 1f,
                    )
                }
            },
        ) {}

        // Luces del frente: una capa chica, solo del tamaño de las lámparas.
        Canvas(Modifier.size(170.dp, 170.dp).graphicsLayer()) {
            val t = tick / 1000f
            // Lámpara azul, con su halo latiendo y el reflejo del vidrio.
            val pulse = (1f + sin(t * 2.1f)) / 2f
            val center = Offset(lampX, lampY)
            drawCircle(lamp.copy(alpha = 0.05f + 0.05f * pulse), lampR * 2.3f, center)
            drawCircle(lamp.copy(alpha = 0.16f + 0.10f * pulse), lampR, center)
            drawCircle(
                color = Color.White.copy(alpha = 0.10f + 0.06f * pulse),
                radius = lampR * 0.34f,
                center = Offset(lampX - lampR * 0.32f, lampY - lampR * 0.32f),
            )
            // Los tres pilotos, cada uno con su propio ritmo de parpadeo.
            for (i in 0..2) {
                val c = when (i) { 0 -> red; 1 -> yellow; else -> screen }
                val blink = (1f + sin(t * (1.4f + i * 0.6f) + i)) / 2f
                drawCircle(
                    color = c.copy(alpha = 0.12f + 0.22f * blink),
                    radius = pilotR,
                    center = Offset(lampX + lampR * 1.9f + i * pilotGap, lampY + lampR * 0.55f),
                )
            }
        }
    }
}
