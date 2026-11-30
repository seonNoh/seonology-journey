package com.seonology.journey.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.sp
import com.seonology.journey.R

/** 본문·제목 Inter 400/500/700. 한글·일본어 글리프는 시스템 산세리프로 대체된다. */
val Inter = FontFamily(
    Font(R.font.inter_regular, FontWeight.Normal),
    Font(R.font.inter_medium, FontWeight.Medium),
    Font(R.font.inter_bold, FontWeight.Bold),
)

/** 시각·열차 번호·좌표용 고정폭(--font-mono 의 ui-monospace 에 해당하는 시스템 고정폭). */
val Mono: FontFamily = FontFamily.Monospace

// Mobilekit $letterSpacing -0.015rem = -0.24px, $lineHeight 1.55rem = 24.8px
private val BodyTracking = (-0.24).sp
private val BodyLeading = 24.8.sp

/**
 * 설계서 8.2 모바일 타이포그래피(34/24/17/15/13/11px)를 Material 서체표에 1:1 로 옮긴다.
 * - displaySmall 34 대제목, headlineSmall 24 카드 제목, titleMedium 17(500) 헤더 pageTitle,
 *   bodyLarge 15 본문, bodyMedium 13 보조, labelSmall 11 캡션
 */
val JourneyTypography = Typography(
    displaySmall = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 34.sp, lineHeight = 1.3.em),
    headlineSmall = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 24.sp, lineHeight = 1.3.em),
    titleLarge = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Bold, fontSize = 20.sp, lineHeight = 1.4.em),
    titleMedium = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 17.sp, lineHeight = 1.3.em),
    titleSmall = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 15.sp, lineHeight = BodyLeading),
    bodyLarge = TextStyle(
        fontFamily = Inter,
        fontWeight = FontWeight.Normal,
        fontSize = 15.sp,
        lineHeight = BodyLeading,
        letterSpacing = BodyTracking,
    ),
    bodyMedium = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Normal, fontSize = 13.sp, lineHeight = 1.4.em),
    bodySmall = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Normal, fontSize = 11.sp, lineHeight = 1.5.em),
    labelLarge = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 13.sp, lineHeight = 1.2.em),
    labelMedium = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 11.sp, lineHeight = 1.2.em),
    labelSmall = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Normal, fontSize = 11.sp, lineHeight = 1.5.em),
)

val MonoCaption = TextStyle(fontFamily = Mono, fontSize = 11.sp, lineHeight = 1.5.em)
val MonoBody = TextStyle(fontFamily = Mono, fontSize = 15.sp, lineHeight = BodyLeading)

/** Material 구성 요소(다이얼로그, 메뉴 등)도 같은 색 묶음을 쓰게 한다. */
private fun colorSchemeOf(p: JourneyPalette): ColorScheme {
    val base = if (p.isDark) darkColorScheme() else lightColorScheme()
    return base.copy(
        primary = p.primary,
        onPrimary = p.onPrimary,
        primaryContainer = p.primaryTint,
        onPrimaryContainer = p.primary,
        secondary = p.textBody,
        onSecondary = p.white,
        secondaryContainer = p.gray05,
        onSecondaryContainer = p.text,
        tertiary = p.success,
        tertiaryContainer = p.successTint,
        background = p.white,
        onBackground = p.text,
        surface = p.white,
        onSurface = p.text,
        surfaceVariant = p.gray05,
        onSurfaceVariant = p.textBody,
        surfaceContainer = p.white,
        surfaceContainerLow = p.white,
        surfaceContainerHigh = p.white,
        surfaceContainerHighest = p.gray05,
        outline = p.line,
        outlineVariant = p.border,
        error = p.danger,
        onError = p.onPrimary,
        scrim = p.scrim,
    )
}

private val JourneyShapes = Shapes(
    small = RoundedCornerShape(JourneyDimens.RadiusButton),
    medium = RoundedCornerShape(JourneyDimens.RadiusCard),
    large = RoundedCornerShape(JourneyDimens.RadiusSheet),
    extraLarge = RoundedCornerShape(JourneyDimens.RadiusModal),
)

@Composable
fun JourneyTheme(dark: Boolean = isSystemInDarkTheme(), content: @Composable () -> Unit) {
    val palette = if (dark) DarkPalette else LightPalette
    CompositionLocalProvider(LocalJourneyPalette provides palette) {
        MaterialTheme(
            colorScheme = colorSchemeOf(palette),
            typography = JourneyTypography,
            shapes = JourneyShapes,
            content = content,
        )
    }
}
