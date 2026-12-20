package io.github.pandaakira.apppanda.ui.theme

import androidx.compose.material3.Typography
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp

/** Fuente del tema. `Default` conserva el look mixto del tema incluido
 *  (titulares monospace + cuerpo sans); el resto aplica una sola familia. */
enum class PandaFont { Default, Sans, Serif, Mono }

fun pandaFontFromName(name: String): PandaFont = when (name.trim().lowercase()) {
    "sans" -> PandaFont.Sans
    "serif" -> PandaFont.Serif
    "mono" -> PandaFont.Mono
    else -> PandaFont.Default
}

/** Cifras de ancho fijo: los números que cambian en vivo (CPU, RAM, MB/s) no
 *  hacen bailar el texto en las fuentes proporcionales. */
private const val Tabular = "tnum"

/**
 * Construye la escala tipográfica completa de Material (todas con interlineado
 * propio, para que el texto no se apriete al subir el tamaño de letra del
 * sistema). `accent` va en titulares y etiquetas; `body` en cuerpo, títulos de
 * tarjeta y descripciones. En el tema incluido son distintas (mono + sans); en
 * los demás, la misma familia para todo.
 */
private fun buildTypography(accent: FontFamily, body: FontFamily) = Typography(
    displayLarge = TextStyle(
        fontFamily = accent, fontWeight = FontWeight.Bold,
        fontSize = 44.sp, lineHeight = 50.sp, letterSpacing = (-0.5).sp,
        fontFeatureSettings = Tabular,
    ),
    displayMedium = TextStyle(
        fontFamily = accent, fontWeight = FontWeight.Bold,
        fontSize = 36.sp, lineHeight = 42.sp, letterSpacing = (-0.25).sp,
        fontFeatureSettings = Tabular,
    ),
    displaySmall = TextStyle(
        fontFamily = accent, fontWeight = FontWeight.Bold,
        fontSize = 30.sp, lineHeight = 36.sp,
        fontFeatureSettings = Tabular,
    ),
    headlineLarge = TextStyle(
        fontFamily = accent, fontWeight = FontWeight.Bold,
        fontSize = 28.sp, lineHeight = 34.sp,
        fontFeatureSettings = Tabular,
    ),
    headlineMedium = TextStyle(
        fontFamily = accent, fontWeight = FontWeight.Bold,
        fontSize = 24.sp, lineHeight = 30.sp,
        fontFeatureSettings = Tabular,
    ),
    headlineSmall = TextStyle(
        fontFamily = accent, fontWeight = FontWeight.SemiBold,
        fontSize = 20.sp, lineHeight = 26.sp,
        fontFeatureSettings = Tabular,
    ),
    titleLarge = TextStyle(
        fontFamily = accent, fontWeight = FontWeight.SemiBold,
        fontSize = 18.sp, lineHeight = 24.sp,
        fontFeatureSettings = Tabular,
    ),
    titleMedium = TextStyle(
        fontFamily = body, fontWeight = FontWeight.SemiBold,
        fontSize = 16.sp, lineHeight = 22.sp,
        fontFeatureSettings = Tabular,
    ),
    titleSmall = TextStyle(
        fontFamily = body, fontWeight = FontWeight.SemiBold,
        fontSize = 14.sp, lineHeight = 20.sp,
        fontFeatureSettings = Tabular,
    ),
    bodyLarge = TextStyle(
        fontFamily = body,
        fontSize = 16.sp, lineHeight = 24.sp,
        fontFeatureSettings = Tabular,
    ),
    bodyMedium = TextStyle(
        fontFamily = body,
        fontSize = 14.sp, lineHeight = 20.sp,
        fontFeatureSettings = Tabular,
    ),
    // Descripciones y ayudas: antes usaba la fuente de titulares con
    // espaciado extra, que en el tema mixto dejaba párrafos monoespaciados.
    bodySmall = TextStyle(
        fontFamily = body,
        fontSize = 12.sp, lineHeight = 17.sp, letterSpacing = 0.1.sp,
        fontFeatureSettings = Tabular,
    ),
    labelLarge = TextStyle(
        fontFamily = body, fontWeight = FontWeight.Medium,
        fontSize = 14.sp, lineHeight = 20.sp,
        fontFeatureSettings = Tabular,
    ),
    labelMedium = TextStyle(
        fontFamily = accent, fontWeight = FontWeight.Medium,
        fontSize = 12.sp, lineHeight = 16.sp, letterSpacing = 0.3.sp,
        fontFeatureSettings = Tabular,
    ),
    // Rótulos de tarjeta en mayúsculas.
    labelSmall = TextStyle(
        fontFamily = accent, fontWeight = FontWeight.Medium,
        fontSize = 11.sp, lineHeight = 16.sp, letterSpacing = 1.sp,
        fontFeatureSettings = Tabular,
    ),
)

fun pandaTypography(font: PandaFont): Typography = when (font) {
    PandaFont.Default -> buildTypography(FontFamily.Monospace, FontFamily.SansSerif)
    PandaFont.Sans -> buildTypography(FontFamily.SansSerif, FontFamily.SansSerif)
    PandaFont.Serif -> buildTypography(FontFamily.Serif, FontFamily.Serif)
    PandaFont.Mono -> buildTypography(FontFamily.Monospace, FontFamily.Monospace)
}

/** Tipografía del tema incluido (mono + sans). */
val PandaTypography = pandaTypography(PandaFont.Default)
