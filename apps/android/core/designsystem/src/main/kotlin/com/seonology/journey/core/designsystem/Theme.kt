package com.seonology.journey.core.designsystem

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.staticCompositionLocalOf

val LocalJourneyColors = staticCompositionLocalOf { LightColors }

object JourneyTheme {
    val colors: JourneyColors @Composable get() = LocalJourneyColors.current
}

/**
 * Material 부품이 쓰는 색. Material은 `primary`를 글자색과 버튼 바탕에 함께 쓰므로
 * 두 쓰임의 대비를 모두 만족하는 `brandText`를 넣는다. 웹의 `primary`와 같은 처리이다.
 */
internal fun journeyColorScheme(c: JourneyColors): ColorScheme = (if (c.isDark) darkColorScheme() else lightColorScheme()).copy(
    primary = c.brandText, onPrimary = c.brandOn, primaryContainer = c.brandWeak, onPrimaryContainer = c.text, inversePrimary = c.bg,
    secondary = c.text, onSecondary = c.bg, secondaryContainer = c.brandWeak, onSecondaryContainer = c.text,
    tertiary = c.brandText, onTertiary = c.brandOn, tertiaryContainer = c.brandWeak, onTertiaryContainer = c.text,
    background = c.bg, onBackground = c.text, surface = c.bg, onSurface = c.text, surfaceVariant = c.bgWeak, onSurfaceVariant = c.textSub,
    surfaceTint = c.bgRaised, inverseSurface = c.text, inverseOnSurface = c.bg,
    surfaceContainerLowest = c.bg, surfaceContainerLow = c.bgRaised, surfaceContainer = c.bgRaised,
    surfaceContainerHigh = c.bgRaised, surfaceContainerHighest = c.bgWeak,
    error = c.error, onError = c.brandOn, errorContainer = c.bgWeak, onErrorContainer = c.error,
    outline = c.iconSoft, outlineVariant = c.line,
)

private val typography = Typography(
    displayLarge = JourneyType.display, displayMedium = JourneyType.display, displaySmall = JourneyType.display,
    headlineLarge = JourneyType.titleLg, headlineMedium = JourneyType.titleLg, headlineSmall = JourneyType.title,
    titleLarge = JourneyType.title, titleMedium = JourneyType.bodyStrong, titleSmall = JourneyType.subStrong,
    bodyLarge = JourneyType.body, bodyMedium = JourneyType.sub, bodySmall = JourneyType.caption,
    labelLarge = JourneyType.bodyStrong, labelMedium = JourneyType.caption, labelSmall = JourneyType.caption,
)

private val shapes = Shapes(
    small = JourneyShape.cell, medium = JourneyShape.input, large = JourneyShape.button, extraLarge = JourneyShape.card,
)

@Composable
fun JourneyTheme(dark: Boolean = isSystemInDarkTheme(), content: @Composable () -> Unit) {
    val c = if (dark) DarkColors else LightColors
    CompositionLocalProvider(LocalJourneyColors provides c) {
        MaterialTheme(colorScheme = journeyColorScheme(c), typography = typography, shapes = shapes, content = content)
    }
}
