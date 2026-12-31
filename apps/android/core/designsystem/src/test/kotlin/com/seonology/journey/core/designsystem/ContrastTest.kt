package com.seonology.journey.core.designsystem

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.unit.dp
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow

/** WCAG 2.2의 대비. 웹의 `theme/contrast.test.ts`와 같은 식과 같은 조합이다. */
class ContrastTest {
    private val modes = mapOf("밝은 화면" to LightColors, "어두운 화면" to DarkColors)

    private fun luminance(color: Color): Double {
        val argb = color.toArgb()
        fun channel(shift: Int): Double {
            val s = ((argb shr shift) and 0xFF) / 255.0
            return if (s <= 0.04045) s / 12.92 else ((s + 0.055) / 1.055).pow(2.4)
        }
        return 0.2126 * channel(16) + 0.7152 * channel(8) + 0.0722 * channel(0)
    }

    private fun contrast(a: Color, b: Color): Double {
        val x = luminance(a)
        val y = luminance(b)
        return (max(x, y) + 0.05) / (min(x, y) + 0.05)
    }

    private fun check(minimum: Double, pairs: (JourneyColors) -> Map<String, Pair<Color, Color>>) {
        val failures = modes.flatMap { (mode, colors) ->
            pairs(colors).mapNotNull { (name, pair) ->
                val ratio = contrast(pair.first, pair.second)
                if (ratio >= minimum) null else "$mode $name ${"%.2f".format(ratio)}"
            }
        }
        assertTrue(failures.isEmpty(), "$minimum 미만: $failures")
    }

    @Test
    fun `계산식이 기준값과 맞다`() {
        assertEquals(21.0, contrast(Color.Black, Color.White), 0.001)
        assertEquals(4.54, contrast(Color(0xFF767676), Color.White), 0.005)
    }

    @Test
    fun `모든 글자와 바탕은 4점5 이상이다`() = check(4.5) { c ->
        val texts = mapOf("text" to c.text, "textSub" to c.textSub, "brandText" to c.brandText, "error" to c.error, "successText" to c.successText)
        val surfaces = mapOf("bg" to c.bg, "bgWeak" to c.bgWeak, "bgSoft" to c.bgSoft, "bgRaised" to c.bgRaised, "brandWeak" to c.brandWeak)
        buildMap {
            texts.forEach { (t, text) -> surfaces.forEach { (s, surface) -> put("$t/$s", text to surface) } }
        }
    }

    @Test
    fun `버튼과 고른 칩의 글자는 4점5 이상이다`() = check(4.5) { c ->
        mapOf(
            "주요 버튼" to (c.brandOn to c.brand),
            "주요 버튼 누름" to (c.brandOn to c.brandText),
            "고른 칩" to (c.bg to c.text),
            "고른 메뉴" to (c.brandText to c.brandWeak),
        )
    }

    @Test
    fun `Material 부품의 글자는 4점5 이상이다`() = check(4.5) { c ->
        val m = journeyColorScheme(c)
        mapOf(
            "onPrimary/primary" to (m.onPrimary to m.primary),
            "primary/surface" to (m.primary to m.surface),
            "primary/surfaceContainerHigh" to (m.primary to m.surfaceContainerHigh),
            "primary/surfaceContainerHighest" to (m.primary to m.surfaceContainerHighest),
            "onPrimaryContainer/primaryContainer" to (m.onPrimaryContainer to m.primaryContainer),
            "onSecondary/secondary" to (m.onSecondary to m.secondary),
            "onSecondaryContainer/secondaryContainer" to (m.onSecondaryContainer to m.secondaryContainer),
            "onTertiary/tertiary" to (m.onTertiary to m.tertiary),
            "onSurface/surface" to (m.onSurface to m.surface),
            "onSurfaceVariant/surfaceVariant" to (m.onSurfaceVariant to m.surfaceVariant),
            "inverseOnSurface/inverseSurface" to (m.inverseOnSurface to m.inverseSurface),
            "inversePrimary/inverseSurface" to (m.inversePrimary to m.inverseSurface),
            "onError/error" to (m.onError to m.error),
            "onErrorContainer/errorContainer" to (m.onErrorContainer to m.errorContainer),
        )
    }

    @Test
    fun `입력 칸 테두리는 3 이상이다`() = check(3.0) { c -> mapOf("iconSoft/bg" to (c.iconSoft to c.bg)) }

    @Test
    fun `색은 웹의 토큰과 같다`() {
        fun hex(c: JourneyColors) = listOf(
            c.bg, c.bgWeak, c.bgSoft, c.bgRaised, c.text, c.textSub, c.iconSoft, c.line,
            c.brand, c.brandWeak, c.brandText, c.brandOn, c.error, c.warning, c.success, c.successText,
        ).joinToString(" ") { "%06X".format(it.toArgb() and 0xFFFFFF) }
        assertEquals(
            "FFFFFF F4F5F5 E9E9EA FFFFFF 0E0E0F 48484A 8E8E93 E9E9EA 155DFC EFF6FF 1447E6 FFFFFF C10007 FF6900 22C55E 09361B",
            hex(LightColors),
        )
        assertEquals(
            "0E0E0F 242427 2F2F31 242427 FFFFFF C7C7CC AEAEB2 2F2F31 2B7FFF 132150 60A5FA 0E0E0F FFA2A2 F54900 16A34A 86EFAC",
            hex(DarkColors),
        )
    }

    @Test
    fun `아이콘 크기에 맞는 선 굵기를 쓴다`() {
        assertEquals(listOf(1.5f, 1.75f, 2f), listOf(16.dp, 20.dp, 24.dp).map(::strokeFor))
    }

    @Test
    fun `진행률은 0과 1 사이이다`() {
        assertEquals(listOf(0f, 0f, 0.5f, 1f, 1f), listOf(Float.NaN, -1f, 0.5f, 3f, Float.POSITIVE_INFINITY).map(::safeProgress))
    }
}
