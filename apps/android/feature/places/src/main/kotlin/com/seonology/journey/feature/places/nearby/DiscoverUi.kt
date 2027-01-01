package com.seonology.journey.feature.places.nearby

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.adaptive.currentWindowAdaptiveInfoV2
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.showUndo
import com.seonology.journey.feature.places.R
import com.seonology.journey.core.designsystem.R as Design

/** 두 칸으로 나누는 폭. 접는 폰을 펼친 화면부터이다. */
@Composable
internal fun isWide(): Boolean = currentWindowAdaptiveInfoV2().windowSizeClass.isWidthAtLeastBreakpoint(600)

/** 제목, 뒤로 가기, 오른쪽 버튼, 아래의 알림을 갖춘 화면 틀 */
@Composable
internal fun DiscoverFrame(
    title: String,
    snackbar: SnackbarHostState,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
    actions: @Composable RowScope.() -> Unit = {},
    content: @Composable ColumnScope.() -> Unit,
) {
    val c = JourneyTheme.colors
    Box(modifier.fillMaxSize().background(c.bg)) {
        Column(Modifier.fillMaxSize()) {
            Row(Modifier.fillMaxWidth().heightIn(min = 64.dp).padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), onBack, tint = c.text)
                Text(title, Modifier.weight(1f).padding(vertical = 8.dp).semantics { heading() }, color = c.text, style = JourneyType.title)
                actions()
            }
            content()
        }
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottom = LocalFloatingSpace.current))
    }
}

/** 펼친 화면은 목록 오른쪽에 지도를 두고, 접은 화면은 목록만 보여 준다. */
@Composable
internal fun ColumnScope.ListWithMap(list: @Composable (Modifier) -> Unit, map: @Composable (Modifier) -> Unit) {
    if (isWide()) {
        Row(Modifier.fillMaxWidth().weight(1f)) {
            list(Modifier.weight(0.45f).fillMaxHeight())
            map(Modifier.weight(0.55f).fillMaxHeight())
        }
    } else {
        list(Modifier.fillMaxWidth().weight(1f))
    }
}

/** 옆으로 넘기는 칩 한 줄 */
@Composable
internal fun ChipRow(modifier: Modifier = Modifier, content: @Composable RowScope.() -> Unit) {
    Row(
        modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = JourneySpace.page),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}

/** 안내 한 줄과, 필요하면 그 아래의 버튼 */
@Composable
internal fun Notice(text: String, modifier: Modifier = Modifier, actionLabel: String? = null, onAction: () -> Unit = {}) {
    Column(modifier.fillMaxWidth().padding(horizontal = JourneySpace.page), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(text, color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        if (actionLabel != null) JourneyButton(actionLabel, onAction, Modifier.fillMaxWidth(), JourneyButtonStyle.Secondary)
    }
}

/** 화면에 나온 자료의 출처 */
@Composable
internal fun AttributionLines(sources: Iterable<String>, weather: Boolean, modifier: Modifier = Modifier) {
    val lines = Attribution.of(sources, weather)
    if (lines.isEmpty()) return
    Column(modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 12.dp).testTag("attribution")) {
        lines.forEach { Text(it.text(), color = JourneyTheme.colors.textSub, style = JourneyType.caption) }
    }
}

/** 추천에서 빼는 버튼. 화면 읽기에서 어느 장소인지 알 수 있게 이름을 넣는다. */
@Composable
internal fun DismissButton(name: String, onDismiss: () -> Unit) =
    JourneyIconButton(JourneyIcons.Close, stringResource(R.string.discover_dismiss, name), onDismiss)

/** 추천에서 뺀 뒤의 되돌리기 알림. 다른 추천 화면에서 뺀 것도 지금 화면에 이어서 띄운다. */
@Composable
internal fun DismissEffect(dismissals: Dismissals, snackbar: SnackbarHostState) {
    val item by dismissals.current.collectAsStateWithLifecycle()
    val message = item?.let { stringResource(R.string.discover_dismissed, it.name) }
    val undo = stringResource(Design.string.action_undo)
    val failed = stringResource(R.string.discover_dismiss_failed)
    LaunchedEffect(item?.key) {
        val current = item ?: return@LaunchedEffect
        if (snackbar.showUndo(message.orEmpty(), undo)) dismissals.undo(current.key)
    }
    LaunchedEffect(dismissals, failed) { dismissals.failures.collect { snackbar.showSnackbar(failed) } }
}

/** 열 앱이 없으면 아무 일도 하지 않는다. */
internal fun Context.start(intent: Intent) {
    try {
        startActivity(intent)
    } catch (_: ActivityNotFoundException) {
    } catch (_: SecurityException) {
    }
}
