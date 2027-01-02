package com.seonology.journey.feature.media.cleanup

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.R as Design

/* 지도, 정리할 사진, 올리는 중 화면이 함께 쓰는 부품 */

@Composable
internal fun OrganizeBar(title: String, onBack: () -> Unit, actions: @Composable () -> Unit = {}) {
    Row(Modifier.fillMaxWidth().padding(4.dp), verticalAlignment = Alignment.CenterVertically) {
        JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), onBack)
        Text(title, Modifier.weight(1f).semantics { heading() }, color = JourneyTheme.colors.text, style = JourneyType.title)
        actions()
    }
}

/** 떠 있는 메뉴가 목록의 끝을 가리지 않게 한다. 아래에 [PickedBar]가 있으면([bar]) 그 막대가 메뉴의 자리를 비운다. */
@Composable
internal fun aboveMenu(bar: Boolean = false) = PaddingValues(bottom = if (bar) 0.dp else LocalFloatingSpace.current)

/** 글자를 크게 쓰는 기기에서는 글자와 버튼을 위아래로 놓는다. */
private const val LARGE_TEXT = 1.5f

/** 고른 사진의 수와 동작. 화면 아래에 고정한다. */
@Composable
internal fun PickedBar(text: String, modifier: Modifier = Modifier, actions: @Composable () -> Unit) {
    val c = JourneyTheme.colors
    Box(modifier.fillMaxWidth().background(c.line).padding(top = 1.dp)) {
        val box = Modifier.fillMaxWidth().background(c.bg).padding(horizontal = JourneySpace.page, vertical = 8.dp).padding(bottom = LocalFloatingSpace.current)
        if (LocalDensity.current.fontScale >= LARGE_TEXT) {
            Column(box, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(text, color = c.text, style = JourneyType.sub)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) { actions() }
            }
        } else {
            Row(box, horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(text, Modifier.weight(1f), color = c.text, style = JourneyType.sub)
                actions()
            }
        }
    }
}

/** 사진 위의 선택 표시. 누르는 영역은 48이다. */
@Composable
internal fun BoxScope.PickMark(picked: Boolean, description: String, onToggle: () -> Unit, modifier: Modifier = Modifier) {
    val c = JourneyTheme.colors
    Box(
        modifier.align(Alignment.TopEnd).size(JourneySpace.touch).toggleable(picked, role = Role.Checkbox) { onToggle() }
            .semantics { contentDescription = description },
        contentAlignment = Alignment.Center,
    ) {
        Box(
            Modifier.size(24.dp).background(if (picked) c.brand else c.bg, JourneyShape.pill).border(1.dp, if (picked) c.brand else c.iconSoft, JourneyShape.pill),
            contentAlignment = Alignment.Center,
        ) {
            if (picked) JourneyIcon(JourneyIcons.Check, contentDescription = null, size = 16.dp, tint = c.brandOn)
        }
    }
}
