package com.seonology.journey.ui.theme

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp

/*
 * 설계서 8.2 디자인 토큰. 웹과 같은 값을 쓴다.
 * 근거: Hopper design-system 스펙(cssVariables), Mobilekit _theme-settings.scss·section·framework scss.
 */
object JourneyColors {
    val White = Color(0xFFFFFFFF) // --color-white
    val Gray05 = Color(0xFFF5F5F5) // --color-gray-05
    val Gray10 = Color(0xFFE7E7E7) // --color-gray-10
    val Gray20 = Color(0xFFD9D9D9) // --color-gray-20
    val Border = Color(0xFFE5E5E5) // --border oklch(92.2% 0 0)
    val Line = Color(0xFFE1E1E1) // Mobilekit $colorLine

    val Text = Color(0xFF111111) // --color-gray-100
    val TextBody = Color(0xFF383838) // --color-gray-80
    val Caption = Color(0xFFA1A1A2) // Mobilekit $colorLight

    val Primary = Color(0xFF0E4799) // --color-surface-primary-active
    val PrimaryTint = Color(0xFFE7F8FF) // --color-surface-primary-tint-resting
    val Success = Color(0xFF085E22) // --color-green-70
    val SuccessTint = Color(0xFFE4F6DA) // --color-green-05
    val Warning = Color(0xFFC45000) // --color-orange-50
    val WarningTint = Color(0xFFFFE9D5) // --color-orange-05
    val Danger = Color(0xFFA7061D) // --color-red-60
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
