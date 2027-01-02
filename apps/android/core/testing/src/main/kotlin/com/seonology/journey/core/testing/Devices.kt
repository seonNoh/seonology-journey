package com.seonology.journey.core.testing

import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Surface
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Density
import com.seonology.journey.core.designsystem.JourneyTheme
import org.junit.rules.ExternalResource
import org.robolectric.RuntimeEnvironment

/** 화면 비교에 쓰는 크기. Robolectric의 `@Config(qualifiers = ...)`에 넣는다. */
object Devices {
    const val FOLDED = "ko-w411dp-h915dp-420dpi"
    const val FOLDED_DARK = "ko-w411dp-h915dp-night-420dpi"
    const val FOLDED_JA = "ja-w411dp-h915dp-420dpi"
    const val FOLDED_JA_DARK = "ja-w411dp-h915dp-night-420dpi"
    const val UNFOLDED = "ko-w840dp-h900dp-420dpi"
    const val UNFOLDED_DARK = "ko-w840dp-h900dp-night-420dpi"
    const val UNFOLDED_JA = "ja-w840dp-h900dp-420dpi"
    const val UNFOLDED_JA_DARK = "ja-w840dp-h900dp-night-420dpi"

    /** 접은 화면과 펼친 화면, 한국어와 일본어, 밝은 화면과 어두운 화면, 글자 100%와 200%의 모든 조합(16가지) */
    val ALL: List<DeviceCase> = buildList {
        for (unfolded in listOf(false, true)) {
            for (japanese in listOf(false, true)) {
                for (dark in listOf(false, true)) {
                    for (fontScale in listOf(1f, 2f)) add(DeviceCase(unfolded, japanese, dark, fontScale))
                }
            }
        }
    }
}

/** 화면 비교 조건 하나. `ParameterizedRobolectricTestRunner`의 값으로 쓰고 [DeviceRule]로 적용한다. */
data class DeviceCase(
    val unfolded: Boolean = false,
    val japanese: Boolean = false,
    val dark: Boolean = false,
    val fontScale: Float = 1f,
) {
    val qualifiers: String = listOfNotNull(
        if (japanese) "ja" else "ko",
        if (unfolded) "w840dp-h900dp" else "w411dp-h915dp",
        if (dark) "night" else null,
        "420dpi",
    ).joinToString("-")

    /** 그림 파일 이름에 붙인다. 예: `folded-ko-light-200` */
    override fun toString(): String = listOfNotNull(
        if (unfolded) "unfolded" else "folded",
        if (japanese) "ja" else "ko",
        if (dark) "dark" else "light",
        if (fontScale == 1f) null else (fontScale * 100).toInt().toString(),
    ).joinToString("-")
}

/** 화면 크기, 언어, 화면 모드, 글자 크기를 바꾼다. 대화 상자는 창이 따로여서 [JourneyTestContent]의 글자 배율을 받지 않는다. Activity가 뜨기 전에 실행되도록 Compose 규칙보다 앞 순서(`order = 0`)에 둔다. */
class DeviceRule private constructor(private val qualifiers: String, private val fontScale: Float) : ExternalResource() {
    constructor(device: DeviceCase) : this(device.qualifiers, device.fontScale)
    constructor(device: FoldCase) : this(device.qualifiers, 1f)

    override fun before() {
        RuntimeEnvironment.setQualifiers(qualifiers)
        RuntimeEnvironment.setFontScale(fontScale)
    }
}

/**
 * 앱과 같은 바탕색과 글자색을 입혀 화면을 그린다. [fontScale]은 기기의 글자 크기 설정이다.
 * 바로 아래의 부품은 화면 크기로 늘어나므로 부품 하나를 잴 때는 `Box`나 `Column`으로 감싼다.
 */
@Composable
fun JourneyTestContent(fontScale: Float = 1f, content: @Composable () -> Unit) {
    val density = Density(LocalDensity.current.density, fontScale)
    CompositionLocalProvider(LocalDensity provides density) {
        JourneyTheme { Surface(Modifier.fillMaxSize(), content = content) }
    }
}
