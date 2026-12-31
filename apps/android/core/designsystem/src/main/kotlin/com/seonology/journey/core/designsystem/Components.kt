package com.seonology.journey.core.designsystem

import androidx.annotation.DrawableRes
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.indication
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.selectable
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/** 글자를 크게 쓰는 기기. 한 줄에 나란히 두던 내용을 위아래로 놓아 잘리지 않게 한다. */
@Composable
internal fun isLargeText(): Boolean = LocalDensity.current.fontScale >= 1.5f

/** 떠 있는 요소의 바탕. 밝은 화면은 그림자, 어두운 화면은 테두리로 구분한다. */
internal fun Modifier.floating(shape: Shape, color: Color, c: JourneyColors): Modifier {
    val lifted = if (c.isDark) border(1.dp, c.line, shape) else shadow(8.dp, shape)
    return lifted.background(color, shape)
}

/** 사진이나 목록이 가장자리까지 닿으면 [padded]를 끈다. */
@Composable
fun JourneyCard(
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
    padded: Boolean = true,
    content: @Composable ColumnScope.() -> Unit,
) {
    val c = JourneyTheme.colors
    val border = BorderStroke(1.dp, c.line)
    val elevation = if (c.isDark) 0.dp else 1.dp
    val body: @Composable () -> Unit = { Column(Modifier.padding(if (padded) JourneySpace.card else 0.dp), content = content) }
    if (onClick == null) {
        Surface(
            modifier = modifier, shape = JourneyShape.card, color = c.bgRaised, contentColor = c.text,
            shadowElevation = elevation, border = border, content = body,
        )
    } else {
        Surface(
            onClick = onClick, modifier = modifier, shape = JourneyShape.card, color = c.bgRaised, contentColor = c.text,
            shadowElevation = elevation, border = border, content = body,
        )
    }
}

/**
 * 두 줄은 높이 76, 한 줄은 48. [leading]을 넣으면 [icon] 대신 그린다.
 * 부제는 [subtitleLines]줄까지 쓴다. 주소나 설명처럼 끝까지 읽어야 하는 부제는 줄 수를 늘린다.
 * 글자를 크게 쓰는 기기에서는 줄 수를 제한하지 않고 [trailing]이 아래 줄로 내려간다.
 */
@Composable
fun ListRow(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    @DrawableRes icon: Int? = null,
    leading: (@Composable () -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
    selected: Boolean = false,
    subtitleLines: Int = 1,
    onClickLabel: String? = null,
    onClick: (() -> Unit)? = null,
) {
    val c = JourneyTheme.colors
    val large = isLargeText()
    var row = modifier.fillMaxWidth().background(if (selected) c.bgSoft else Color.Transparent)
    if (onClick != null) {
        row = row.semantics { if (selected) this.selected = true }.clickable(onClickLabel = onClickLabel, role = Role.Button, onClick = onClick)
    }
    Row(
        row.heightIn(min = if (subtitle == null) 48.dp else 76.dp)
            .padding(horizontal = JourneySpace.page, vertical = if (subtitle == null) 4.dp else 12.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (leading != null) leading() else if (icon != null) IconTile(icon)
        Column(Modifier.weight(1f)) {
            Text(title, color = c.text, style = JourneyType.bodyStrong, maxLines = if (large) Int.MAX_VALUE else 1, overflow = TextOverflow.Ellipsis)
            if (subtitle != null) {
                Text(
                    subtitle, color = c.textSub, style = JourneyType.sub,
                    maxLines = if (large) Int.MAX_VALUE else subtitleLines, overflow = TextOverflow.Ellipsis,
                )
            }
            if (large && trailing != null) Box(Modifier.align(Alignment.End)) { trailing() }
        }
        if (!large && trailing != null) trailing()
    }
}

/** 목록 행의 앞 타일. 40, 둥글기 12 */
@Composable
fun IconTile(@DrawableRes icon: Int, modifier: Modifier = Modifier) {
    val c = JourneyTheme.colors
    Box(modifier.size(40.dp).background(c.bgWeak, JourneyShape.input), contentAlignment = Alignment.Center) {
        JourneyIcon(icon, contentDescription = null, size = 20.dp, tint = c.textSub)
    }
}

/** 보이는 높이 32, 누르는 높이 44. 고르면 글자색 바탕으로 바뀐다. */
@Composable
fun JourneyChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    @DrawableRes icon: Int? = null,
    enabled: Boolean = true,
) {
    val c = JourneyTheme.colors
    val source = remember { MutableInteractionSource() }
    val content = if (selected) c.bg else c.text
    Box(
        modifier.heightIn(min = 44.dp)
            .selectable(
                selected = selected,
                interactionSource = source,
                indication = null, // 누름 효과는 보이는 알약 안에만 그린다
                enabled = enabled,
                role = Role.Checkbox,
                onClick = onClick,
            ),
        contentAlignment = Alignment.Center,
    ) {
        Row(
            Modifier.clip(JourneyShape.pill)
                .background(if (selected) c.text else c.bg)
                .border(1.dp, if (selected) c.text else c.line, JourneyShape.pill)
                .indication(source, LocalIndication.current)
                .heightIn(min = 32.dp)
                .padding(horizontal = 12.dp, vertical = 4.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (icon != null) JourneyIcon(icon, contentDescription = null, size = 16.dp, tint = content)
            Text(label, color = content, style = JourneyType.sub, fontWeight = FontWeight.Medium)
        }
    }
}

enum class JourneyButtonStyle { Primary, Secondary, Danger, Ghost }

/** 둥글기 16, 높이 48 이상 */
@Composable
fun JourneyButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    style: JourneyButtonStyle = JourneyButtonStyle.Primary,
    @DrawableRes icon: Int? = null,
    enabled: Boolean = true,
) {
    val c = JourneyTheme.colors
    val container = when {
        !enabled -> c.bgSoft
        style == JourneyButtonStyle.Primary -> c.brand
        style == JourneyButtonStyle.Secondary -> c.bgWeak
        style == JourneyButtonStyle.Danger -> c.bgRaised
        else -> Color.Transparent
    }
    val content = when {
        !enabled -> c.textSub
        style == JourneyButtonStyle.Primary -> c.brandOn
        style == JourneyButtonStyle.Danger -> c.error
        else -> c.text
    }
    Surface(
        onClick = onClick,
        modifier = modifier.semantics { role = Role.Button },
        enabled = enabled,
        shape = JourneyShape.button,
        color = container,
        contentColor = content,
        border = if (enabled && style == JourneyButtonStyle.Danger) BorderStroke(1.dp, c.error) else null,
    ) {
        Row(
            Modifier.heightIn(min = JourneySpace.touch).padding(horizontal = 16.dp, vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (icon != null) JourneyIcon(icon, contentDescription = null, size = 20.dp)
            Text(text, style = JourneyType.bodyStrong, textAlign = TextAlign.Center)
        }
    }
}

/** 아이콘만 있는 버튼. 누르는 영역 48 */
@Composable
fun JourneyIconButton(
    @DrawableRes icon: Int,
    contentDescription: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    tint: Color = JourneyTheme.colors.textSub,
) {
    Box(
        modifier.size(JourneySpace.touch).clip(JourneyShape.pill).clickable(enabled = enabled, role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        JourneyIcon(icon, contentDescription, tint = if (enabled) tint else JourneyTheme.colors.iconSoft)
    }
}

/** 구역 제목과 오른쪽 동작 */
@Composable
fun SectionHeader(
    title: String,
    modifier: Modifier = Modifier,
    actionLabel: String? = null,
    onAction: (() -> Unit)? = null,
) {
    val c = JourneyTheme.colors
    Row(
        modifier.fillMaxWidth().heightIn(min = JourneySpace.touch),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(title, Modifier.weight(1f).semantics { heading() }, color = c.text, style = JourneyType.title)
        if (actionLabel != null && onAction != null) {
            Box(
                Modifier.heightIn(min = JourneySpace.touch).clip(JourneyShape.input)
                    .clickable(role = Role.Button, onClick = onAction).padding(horizontal = 8.dp),
                contentAlignment = Alignment.Center,
            ) { Text(actionLabel, color = c.brandText, style = JourneyType.subStrong) }
        }
    }
}

enum class StatusTone { Neutral, Brand, Success, Warning, Error }

/** 상태를 적은 작은 알약. 색만으로 뜻을 전하지 않도록 글자를 반드시 넣는다. */
@Composable
fun StatusPill(
    text: String,
    modifier: Modifier = Modifier,
    tone: StatusTone = StatusTone.Neutral,
    @DrawableRes icon: Int? = null,
) {
    val c = JourneyTheme.colors
    val content = when (tone) {
        StatusTone.Neutral -> c.textSub
        StatusTone.Brand -> c.brandText
        StatusTone.Success -> c.successText
        StatusTone.Warning -> c.text
        StatusTone.Error -> c.error
    }
    val iconTint = when (tone) {
        StatusTone.Success -> c.success
        StatusTone.Warning -> c.warning
        else -> content
    }
    val shown = icon ?: if (tone == StatusTone.Warning) JourneyIcons.Warning else null
    Pill(text, if (tone == StatusTone.Brand) c.brandWeak else c.bgWeak, content, modifier) {
        if (shown != null) JourneyIcon(shown, contentDescription = null, size = 16.dp, tint = iconTint)
    }
}

/** [StatusPill]과 [SyncBadge]의 공통 모양. 높이 24 이상, 글자 12 */
@Composable
internal fun Pill(text: String, container: Color, content: Color, modifier: Modifier = Modifier, icon: @Composable () -> Unit) {
    Row(
        modifier.background(container, JourneyShape.pill).heightIn(min = 24.dp)
            .padding(horizontal = 8.dp, vertical = 2.dp).semantics(mergeDescendants = true) {},
        horizontalArrangement = Arrangement.spacedBy(4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        icon()
        Text(text, color = content, style = JourneyType.caption)
    }
}

/** 내용이 없는 화면. 첫 동작은 하나만 둔다. */
@Composable
fun EmptyState(
    title: String,
    modifier: Modifier = Modifier,
    description: String? = null,
    @DrawableRes icon: Int? = null,
    actionLabel: String? = null,
    onAction: (() -> Unit)? = null,
) {
    val c = JourneyTheme.colors
    Column(
        modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 32.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (icon != null) IconTile(icon)
        Text(title, color = c.text, style = JourneyType.title, textAlign = TextAlign.Center)
        if (description != null) Text(description, color = c.textSub, style = JourneyType.sub, textAlign = TextAlign.Center)
        if (actionLabel != null && onAction != null) JourneyButton(actionLabel, onAction, Modifier.padding(top = 8.dp))
    }
}
