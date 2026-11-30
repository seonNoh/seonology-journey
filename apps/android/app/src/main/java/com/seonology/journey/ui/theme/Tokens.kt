package com.seonology.journey.ui.theme

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp

/*
 * 설계서 8.2 디자인 토큰. 웹과 같은 값을 쓴다.
 * 근거: Hopper design-system 스펙(cssVariables), Mobilekit _theme-settings.scss·section·framework scss.
 */
/** 한 모드의 색 묶음. 라이트 값은 v3.0 까지 쓰던 값 그대로이다. */
@Immutable
data class JourneyPalette(
    val white: Color,
    val gray05: Color,
    val gray10: Color,
    val gray20: Color,
    val border: Color,
    val line: Color,
    val text: Color,
    val textBody: Color,
    val caption: Color,
    val primary: Color,
    val primaryTint: Color,
    val onPrimary: Color,
    val success: Color,
    val successTint: Color,
    val warning: Color,
    val warningTint: Color,
    val danger: Color,
    val scrim: Color,
    val onScrim: Color,
    val switchThumbOff: Color,
    val isDark: Boolean,
)

val LightPalette = JourneyPalette(
    white = Color(0xFFFFFFFF), // --color-white
    gray05 = Color(0xFFF5F5F5), // --color-gray-05
    gray10 = Color(0xFFE7E7E7), // --color-gray-10
    gray20 = Color(0xFFD9D9D9), // --color-gray-20
    border = Color(0xFFE5E5E5), // --border oklch(92.2% 0 0)
    line = Color(0xFFE1E1E1), // Mobilekit $colorLine
    text = Color(0xFF111111), // --color-gray-100
    textBody = Color(0xFF383838), // --color-gray-80
    caption = Color(0xFFA1A1A2), // Mobilekit $colorLight
    primary = Color(0xFF0E4799), // --color-surface-primary-active
    primaryTint = Color(0xFFE7F8FF), // --color-surface-primary-tint-resting
    onPrimary = Color(0xFFFFFFFF), // 주 색 위 글자(기존 White)
    success = Color(0xFF085E22), // --color-green-70
    successTint = Color(0xFFE4F6DA), // --color-green-05
    warning = Color(0xFFC45000), // --color-orange-50
    warningTint = Color(0xFFFFE9D5), // --color-orange-05
    danger = Color(0xFFA7061D), // --color-red-60
    scrim = Color(0xFF111111), // --color-surface-accent-resting, 두 모드 공통
    onScrim = Color(0xFFFFFFFF),
    switchThumbOff = Color(0xFFFFFFFF), // 꺼진 토글 손잡이(기존 흰 손잡이)
    isDark = false,
)

/**
 * 다크 값. Raycast spec/design-system cssVariables(001-inspo/site/raycast-com)에서 가져온다. 웹 tokens.css 와 같다.
 * 옅은 면(Tint)은 반투명 15% 값을 --color-bg 위에 겹친 불투명 값이다.
 */
val DarkPalette = JourneyPalette(
    white = Color(0xFF07080A), // --color-bg
    gray05 = Color(0xFF101111), // --color-bg-100
    gray10 = Color(0xFF18191A), // --color-bg-200
    gray20 = Color(0xFF313133), // --color-bg-300
    border = Color(0xFF242728), // --color-border
    line = Color(0xFF242728), // --color-border
    text = Color(0xFFF4F4F6), // --color-fg
    textBody = Color(0xFFC2C7CA), // --color-fg-200
    caption = Color(0xFF78787C), // --color-fg-300
    primary = Color(0xFF57C1FF), // --color-blue
    primaryTint = Color(0xFF13242F), // --color-blue-transparent
    onPrimary = Color(0xFF18191A), // --color-button-fg, 주 색 위 흰 글자는 대비 2.00
    success = Color(0xFF59D499), // --color-green
    successTint = Color(0xFF13271F), // --color-green-transparent
    warning = Color(0xFFFFC533), // --color-yellow
    warningTint = Color(0xFF2C2410), // --color-yellow-transparent
    danger = Color(0xFFFF6161), // --color-red
    scrim = Color(0xFF111111), // 라이트와 같다
    onScrim = Color(0xFFFFFFFF),
    switchThumbOff = Color(0xFFC2C7CA), // --color-fg-200
    isDark = true,
)

val LocalJourneyPalette = staticCompositionLocalOf { LightPalette }

/** 화면에서 쓰는 색. 지금 모드(LocalJourneyPalette)의 값을 돌려준다. */
object JourneyColors {
    val White: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.white
    val Gray05: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.gray05
    val Gray10: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.gray10
    val Gray20: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.gray20
    val Border: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.border
    val Line: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.line

    val Text: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.text
    val TextBody: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.textBody
    val Caption: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.caption

    val Primary: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.primary
    val PrimaryTint: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.primaryTint
    val OnPrimary: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.onPrimary
    val Success: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.success
    val SuccessTint: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.successTint
    val Warning: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.warning
    val WarningTint: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.warningTint
    val Danger: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.danger

    val Scrim: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.scrim
    val OnScrim: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.onScrim
    val SwitchThumbOff: Color @Composable @ReadOnlyComposable get() = LocalJourneyPalette.current.switchThumbOff
}

object JourneyDimens {
    val BarHeight = 56.dp // .appHeader, .appBottomMenu min-height
    val ActionButton = 50.dp // .appBottomMenu .action-button
    val TimelineInset = 80.dp // .timeline.timed padding-left
    val TimelineTimeWidth = 70.dp // .timeline.timed .time width
    val TimelineLine = 2.dp // .timeline:before width
    val TimelineDot = 12.dp // .timeline .dot
    val TimelineDotRing = 3.dp // box-shadow 0 0 0 3px #FFF
    val TimelineContentStart = 20.dp // .timeline .content padding-left
    val TimelineItemGap = 40.dp // .timeline .item margin-bottom
    val SheetInset = 16.dp // .offcanvas.action-sheet.inset left/right/bottom
    val ListItemMinHeight = 50.dp // .listview > li, .action-button-list .btn min-height
    val ButtonHeight = 40.dp // .btn height
    val ButtonLargeHeight = 48.dp // .btn-lg height
    val Gutter = 16.dp // Mobilekit 좌우 패딩, --spacing-200
    val Space8 = 8.dp
    val Space20 = 20.dp
    val Space24 = 24.dp
    val Space36 = 36.dp
    val Space48 = 48.dp
    val Hairline = 1.dp

    val RadiusButton = 8.dp // --radius-md
    val RadiusCard = 12.dp // --radius-lg
    val RadiusSheet = 16.dp // .action-sheet.inset border-radius
    val RadiusModal = 24.dp // --radius-2xl
    val RadiusPill = 50.dp // radiusScale 50

    val SearchHeight = 36.dp // .searchbox .form-control height
    val SearchIconBox = 36.dp // .searchbox .input-icon width·height
    val SearchIcon = 26.dp // .searchbox .input-icon font-size

    val FieldHeight = 42.dp // .form-group.boxed .form-control height
    val FieldRadius = 6.dp // Mobilekit $borderRadius
    val FieldPaddingStart = 16.dp // .form-group.boxed .form-control padding-left
    val FieldLabelGap = 8.dp // .form-group.boxed .form-label margin-bottom
    val FieldGroupPadding = 8.dp // .form-group.boxed padding 8px 0
}
