package com.seonology.journey.core.designsystem

import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/**
 * 웹의 `theme/tokens.css`와 이름과 값이 같다. 조합별 대비는 `ContrastTest`가 검사한다.
 *
 * [brand]는 버튼 바탕과 진행 막대에만 쓴다. 파란 글자는 [brandText], [brand] 위의 글자와 아이콘은 [brandOn]이다.
 * [iconSoft], [warning], [success]는 아이콘과 막대에만 쓰고 글자에는 쓰지 않는다.
 */
@Immutable
data class JourneyColors(
    val bg: Color, val bgWeak: Color, val bgSoft: Color, val bgRaised: Color,
    val text: Color, val textSub: Color, val iconSoft: Color, val line: Color,
    val brand: Color, val brandWeak: Color, val brandText: Color, val brandOn: Color,
    val error: Color, val warning: Color, val success: Color, val successText: Color,
) {
    val chart = listOf(Color(0xFF155DFC), Color(0xFF7D52F4), Color(0xFF22D3BB), Color(0xFFFE9A00), Color(0xFFD1D1D6))
    val isDark = bg.luminance() < 0.5f
}

val LightColors = JourneyColors(
    bg = Color(0xFFFFFFFF), bgWeak = Color(0xFFF4F5F5), bgSoft = Color(0xFFE9E9EA), bgRaised = Color(0xFFFFFFFF),
    text = Color(0xFF0E0E0F), textSub = Color(0xFF48484A), iconSoft = Color(0xFF8E8E93), line = Color(0xFFE9E9EA),
    brand = Color(0xFF155DFC), brandWeak = Color(0xFFEFF6FF), brandText = Color(0xFF1447E6), brandOn = Color(0xFFFFFFFF),
    error = Color(0xFFC10007), warning = Color(0xFFFF6900), success = Color(0xFF22C55E), successText = Color(0xFF09361B),
)

val DarkColors = JourneyColors(
    bg = Color(0xFF0E0E0F), bgWeak = Color(0xFF242427), bgSoft = Color(0xFF2F2F31), bgRaised = Color(0xFF242427),
    text = Color(0xFFFFFFFF), textSub = Color(0xFFC7C7CC), iconSoft = Color(0xFFAEAEB2), line = Color(0xFF2F2F31),
    brand = Color(0xFF2B7FFF), brandWeak = Color(0xFF132150), brandText = Color(0xFF60A5FA), brandOn = Color(0xFF0E0E0F),
    error = Color(0xFFFFA2A2), warning = Color(0xFFF54900), success = Color(0xFF16A34A), successText = Color(0xFF86EFAC),
)

/** 라틴 문자와 숫자는 Inter, 한글과 일본어는 기기 글꼴로 그린다. 600은 가장 가까운 700으로 그린다. */
val Inter = FontFamily(
    Font(R.font.inter_regular, FontWeight.Normal),
    Font(R.font.inter_medium, FontWeight.Medium),
    Font(R.font.inter_bold, FontWeight.Bold),
)

private fun style(size: Int, line: Int, weight: Int) = TextStyle(
    fontFamily = Inter,
    fontSize = size.sp,
    lineHeight = line.sp,
    fontWeight = FontWeight(weight),
    fontFeatureSettings = "tnum", // 같은 폭 숫자
)

object JourneyType {
    val display = style(48, 52, 600)
    val titleLg = style(30, 36, 600)
    val title = style(20, 28, 600)
    val body = style(16, 24, 400)
    val bodyStrong = style(16, 24, 600)
    val sub = style(14, 20, 400)
    val subStrong = style(14, 20, 600)
    val caption = style(12, 16, 500)
}

object JourneyShape {
    val cell = RoundedCornerShape(8.dp)
    val input = RoundedCornerShape(12.dp)
    val button = RoundedCornerShape(16.dp)
    val card = RoundedCornerShape(24.dp)
    val sheet = RoundedCornerShape(topStart = 32.dp, topEnd = 32.dp)
    val pill = RoundedCornerShape(percent = 50)
}

object JourneySpace {
    /** 화면 좌우 */
    val page = 16.dp

    /** 카드 안쪽 */
    val card = 16.dp

    /** 구역 사이 */
    val section = 24.dp

    /** 누르는 영역의 최소 크기 */
    val touch = 48.dp
}

/** 밀리초. 기기의 「애니메이션 삭제」 설정은 Compose가 따른다. */
object JourneyMotion {
    const val PRESS = 120
    const val CHANGE = 200
    const val SCREEN = 320
}
