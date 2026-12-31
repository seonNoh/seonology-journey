package com.seonology.journey.core.designsystem

import androidx.annotation.DrawableRes
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Text
import androidx.compose.material3.VerticalDivider
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.DpOffset
import androidx.compose.ui.unit.dp

/** 화면 아래에 떠 있는 메뉴와 기록 버튼이 가리는 높이. 스크롤하는 화면은 맨 아래에 이만큼 여백을 둔다. */
val LocalFloatingSpace = compositionLocalOf { 0.dp }

/** 메뉴 하나. [key]는 화면을 구분하는 값이고 [label]은 이미 번역한 글자이다. */
@Immutable
data class JourneyNavItem(val key: String, val label: String, @param:DrawableRes val icon: Int)

/** 600dp 미만의 아래 막대. 340×62 알약, 아이콘 24와 글자 12. 화면 아래 여백과 안전 영역은 부르는 쪽에서 준다. */
@Composable
fun JourneyNavBar(
    items: List<JourneyNavItem>,
    selectedKey: String?,
    onSelect: (JourneyNavItem) -> Unit,
    modifier: Modifier = Modifier,
) {
    val c = JourneyTheme.colors
    Row(
        modifier.testTag("nav-bar").widthIn(max = 340.dp).fillMaxWidth()
            .floating(JourneyShape.pill, c.bgRaised, c).padding(4.dp).selectableGroup(),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        items.forEach { item ->
            val selected = item.key == selectedKey
            val content = if (selected) c.brandText else c.textSub
            Column(
                Modifier.weight(1f).heightIn(min = 54.dp).clip(JourneyShape.pill)
                    .background(if (selected) c.brandWeak else Color.Transparent)
                    .selectable(selected = selected, role = Role.Tab, onClick = { onSelect(item) })
                    .padding(horizontal = 4.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
            ) {
                JourneyIcon(item.icon, contentDescription = null, tint = content)
                Text(item.label, color = content, style = JourneyType.caption, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

/**
 * 600dp 이상의 왼쪽 메뉴. 폭 72에 아이콘만 두고, [wide]이면 폭 88에 이름을 함께 둔다.
 * [header]는 맨 위, [footer]는 맨 아래에 놓는다.
 */
@Composable
fun JourneyNavRail(
    items: List<JourneyNavItem>,
    selectedKey: String?,
    onSelect: (JourneyNavItem) -> Unit,
    modifier: Modifier = Modifier,
    wide: Boolean = false,
    header: (@Composable () -> Unit)? = null,
    footer: (@Composable () -> Unit)? = null,
) {
    val c = JourneyTheme.colors
    Row(modifier.testTag("nav-rail").fillMaxHeight().background(c.bg)) {
        Column(
            Modifier.width(if (wide) 87.dp else 71.dp).fillMaxHeight().padding(vertical = 12.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            header?.invoke()
            Column(
                Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 8.dp).selectableGroup(),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items.forEach { item -> RailItem(item, item.key == selectedKey, wide) { onSelect(item) } }
            }
            footer?.invoke()
        }
        VerticalDivider(thickness = 1.dp, color = c.line)
    }
}

@Composable
private fun RailItem(item: JourneyNavItem, selected: Boolean, wide: Boolean, onClick: () -> Unit) {
    val c = JourneyTheme.colors
    val content = if (selected) c.brandText else c.textSub
    val size = if (wide) Modifier.fillMaxWidth().heightIn(min = 56.dp) else Modifier.size(JourneySpace.touch)
    Column(
        size.clip(JourneyShape.button)
            .background(if (selected) c.brandWeak else Color.Transparent)
            .selectable(selected = selected, role = Role.Tab, onClick = onClick)
            .padding(vertical = if (wide) 6.dp else 0.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(4.dp, Alignment.CenterVertically),
    ) {
        JourneyIcon(item.icon, contentDescription = if (wide) null else item.label, tint = content)
        if (wide) Text(item.label, color = content, style = JourneyType.caption, textAlign = TextAlign.Center)
    }
}

@Immutable
data class CaptureAction(val key: String, val label: String, @param:DrawableRes val icon: Int, val onSelect: () -> Unit)

/** 오른쪽 아래의 둥근 기록 버튼(56). 누르면 [actions]가 펼쳐지고, 길게 누르면 [onLongClick]을 바로 실행한다. */
@Composable
fun CaptureFab(
    actions: List<CaptureAction>,
    modifier: Modifier = Modifier,
    onLongClickLabel: String? = null,
    onLongClick: (() -> Unit)? = null,
) {
    if (actions.isEmpty()) return
    val c = JourneyTheme.colors
    val label = stringResource(R.string.capture_open)
    var open by rememberSaveable { mutableStateOf(false) }
    Box(modifier) {
        Box(
            Modifier.testTag("capture-fab").size(56.dp).floating(JourneyShape.pill, c.brand, c).clip(JourneyShape.pill)
                .semantics { contentDescription = label }
                .combinedClickable(
                    role = Role.Button,
                    onLongClickLabel = onLongClickLabel,
                    onLongClick = onLongClick,
                    onClick = { open = true },
                ),
            contentAlignment = Alignment.Center,
        ) {
            JourneyIcon(if (open) JourneyIcons.Close else JourneyIcons.Plus, contentDescription = null, tint = c.brandOn)
        }
        DropdownMenu(
            expanded = open,
            onDismissRequest = { open = false },
            modifier = Modifier.widthIn(min = 200.dp),
            offset = DpOffset(0.dp, (-12).dp),
            shape = JourneyShape.card,
            containerColor = c.bgRaised,
        ) {
            actions.forEach { action ->
                DropdownMenuItem(
                    text = { Text(action.label, color = c.text, style = JourneyType.body) },
                    onClick = {
                        open = false
                        action.onSelect()
                    },
                    modifier = Modifier.testTag("capture-${action.key}"),
                    leadingIcon = { JourneyIcon(action.icon, contentDescription = null, tint = c.text) },
                )
            }
        }
    }
}
