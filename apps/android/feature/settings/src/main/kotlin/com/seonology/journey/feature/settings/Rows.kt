package com.seonology.journey.feature.settings

import androidx.annotation.DrawableRes
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.designsystem.IconTile
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.SectionHeader

/** 제목과 설명 아래에 카드 하나를 두는 구역 */
@Composable
internal fun Section(title: String, tag: String, hint: String? = null, content: @Composable ColumnScope.() -> Unit) {
    Column(Modifier.fillMaxWidth().testTag(tag), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        SectionHeader(title)
        if (hint != null) Text(hint, color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        JourneyCard(Modifier.fillMaxWidth(), padded = false, content = content)
    }
}

/**
 * 설정 한 줄. 목록 행(`ListRow`)과 크기와 글자가 같고, 설명이 길어도 줄이지 않고 모두 보여 준다.
 * 글자를 크게 쓰는 기기에서는 [trailing]이 아래 줄로 내려간다.
 */
@Composable
internal fun SettingRow(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    @DrawableRes icon: Int? = null,
    onClick: (() -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
) {
    val c = JourneyTheme.colors
    val below = LocalDensity.current.fontScale >= 1.5f
    val row = modifier.fillMaxWidth().then(if (onClick != null) Modifier.clickable(role = Role.Button, onClick = onClick) else Modifier)
    Row(
        row.heightIn(min = if (subtitle == null) JourneySpace.touch else 76.dp)
            .padding(horizontal = JourneySpace.page, vertical = if (subtitle == null) 4.dp else 12.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) IconTile(icon)
        Column(Modifier.weight(1f)) {
            Text(title, color = c.text, style = JourneyType.bodyStrong)
            if (subtitle != null) Text(subtitle, color = c.textSub, style = JourneyType.sub)
            if (below && trailing != null) Box(Modifier.align(Alignment.End).padding(top = 8.dp)) { trailing() }
        }
        if (!below && trailing != null) trailing()
    }
}

/** 줄 전체를 눌러 켜고 끈다. */
@Composable
internal fun SwitchRow(
    title: String,
    checked: Boolean,
    onChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    enabled: Boolean = true,
) = SettingRow(
    title,
    modifier.toggleable(checked, enabled = enabled, role = Role.Switch, onValueChange = onChange),
    subtitle,
    trailing = { Switch(checked, onCheckedChange = null, enabled = enabled) },
)

/** 카드 안에서 하나만 고르는 줄. [hint]에는 고른 값의 설명을 넣는다. */
@Composable
internal fun <T> ChoiceRow(
    title: String,
    hint: String,
    tag: String,
    options: List<T>,
    selected: T?,
    label: @Composable (T) -> String,
    onSelect: (T) -> Unit,
    enabled: Boolean = true,
) {
    val c = JourneyTheme.colors
    Column(Modifier.fillMaxWidth().testTag(tag).padding(horizontal = JourneySpace.page, vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Column {
            Text(title, color = c.text, style = JourneyType.bodyStrong)
            Text(hint, color = c.textSub, style = JourneyType.sub)
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            options.forEach { JourneyChip(label(it), selected = it == selected, onClick = { onSelect(it) }, modifier = Modifier.testTag("$tag-$it"), enabled = enabled) }
        }
    }
}

@Composable
internal fun RowDivider() = HorizontalDivider(Modifier.padding(horizontal = JourneySpace.page), color = JourneyTheme.colors.line)
