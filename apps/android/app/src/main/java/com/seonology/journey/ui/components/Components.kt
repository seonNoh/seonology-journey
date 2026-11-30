package com.seonology.journey.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CalendarMonth
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Map
import androidx.compose.material.icons.outlined.PhotoCamera
import androidx.compose.material.icons.outlined.PhotoLibrary
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.seonology.journey.ui.theme.JourneyColors
import com.seonology.journey.ui.theme.JourneyDimens

/** 상단 56dp 헤더. 가운데 pageTitle(17sp 500), 아래 1px 경계선(Mobilekit .appHeader). */
@Composable
fun AppHeader(
    title: String,
    modifier: Modifier = Modifier,
    onTitleClick: (() -> Unit)? = null,
    trailing: @Composable RowScope.() -> Unit = {},
) {
    Column(modifier.fillMaxWidth().background(JourneyColors.White)) {
        Box(Modifier.fillMaxWidth().height(JourneyDimens.BarHeight)) {
            Text(
                text = title,
                style = MaterialTheme.typography.titleMedium,
                color = JourneyColors.Text,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier
                    .align(Alignment.Center)
                    .widthIn(max = 260.dp)
                    .then(if (onTitleClick != null) Modifier.clickable(onClick = onTitleClick) else Modifier)
                    .padding(horizontal = 10.dp),
            )
            Row(
                Modifier.align(Alignment.CenterEnd).padding(end = JourneyDimens.Space8),
                verticalAlignment = Alignment.CenterVertically,
                content = trailing,
            )
        }
        HorizontalDivider(thickness = JourneyDimens.Hairline, color = JourneyColors.Line)
    }
}

enum class MainTab(val label: String, val icon: ImageVector) {
    SCHEDULE("일정", Icons.Outlined.CalendarMonth),
    NEARBY("주변 지도", Icons.Outlined.Map),
    GALLERY("갤러리", Icons.Outlined.PhotoLibrary),
    SETTINGS("설정·연동", Icons.Outlined.Settings),
}

/**
 * 하단 내비게이션 5슬롯(Mobilekit .appBottomMenu): 56dp, 위쪽 1px 선, 아이콘 26dp + 라벨,
 * 활성 항목은 주 색과 500 굵기, 가운데 50dp 원형 즉시 촬영 버튼.
 */
@Composable
fun BottomBar(selected: MainTab, onSelect: (MainTab) -> Unit, onCapture: () -> Unit) {
    Column(Modifier.fillMaxWidth().background(JourneyColors.White).navigationBarsPadding()) {
        HorizontalDivider(thickness = JourneyDimens.Hairline, color = JourneyColors.Line)
        Row(
            Modifier.fillMaxWidth().height(JourneyDimens.BarHeight).padding(horizontal = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            BottomItem(MainTab.SCHEDULE, selected, onSelect)
            BottomItem(MainTab.NEARBY, selected, onSelect)
            Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                Box(
                    Modifier
                        .size(JourneyDimens.ActionButton)
                        .background(JourneyColors.Primary, CircleShape)
                        .clickable(role = Role.Button, onClick = onCapture)
                        .semantics { contentDescription = "즉시 촬영" },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(Icons.Outlined.PhotoCamera, contentDescription = null, tint = JourneyColors.OnPrimary, modifier = Modifier.size(26.dp))
                }
            }
            BottomItem(MainTab.GALLERY, selected, onSelect)
            BottomItem(MainTab.SETTINGS, selected, onSelect)
        }
    }
}

@Composable
private fun RowScope.BottomItem(tab: MainTab, selected: MainTab, onSelect: (MainTab) -> Unit) {
    val active = tab == selected
    val color = if (active) JourneyColors.Primary else JourneyColors.Text
    Column(
        Modifier
            .weight(1f)
            .height(JourneyDimens.BarHeight)
            .clickable(role = Role.Tab) { onSelect(tab) },
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Icon(tab.icon, contentDescription = null, tint = color, modifier = Modifier.size(26.dp))
        Spacer(Modifier.height(3.dp))
        Text(
            tab.label,
            style = MaterialTheme.typography.labelSmall,
            fontWeight = if (active) FontWeight.Medium else FontWeight.Normal,
            color = color,
            maxLines = 1,
        )
    }
}

/**
 * 알약형 선택 칩(Hopper 상단 선택기): 반경 50dp, 활성은 주 색 1px 외곽선과 주 색 글자,
 * 비활성은 외곽선 없이 기본 글자색.
 */
@Composable
fun Pill(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
) {
    val shape = RoundedCornerShape(JourneyDimens.RadiusPill)
    Row(
        modifier
            .height(JourneyDimens.ButtonHeight)
            .then(
                if (selected) Modifier.border(BorderStroke(1.dp, JourneyColors.Primary), shape) else Modifier,
            )
            .clip(shape)
            .clickable(role = Role.Tab, onClick = onClick)
            .padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        val color = if (selected) JourneyColors.Primary else JourneyColors.Text
        if (icon != null) {
            Icon(icon, contentDescription = null, tint = color, modifier = Modifier.size(18.dp))
            Spacer(Modifier.width(6.dp))
        }
        Text(label, style = MaterialTheme.typography.labelLarge, color = color, maxLines = 1)
    }
}

@Composable
fun PillRow(modifier: Modifier = Modifier, content: @Composable RowScope.() -> Unit) {
    Row(
        modifier
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState())
            .padding(horizontal = JourneyDimens.Gutter, vertical = JourneyDimens.Space8),
        horizontalArrangement = Arrangement.spacedBy(JourneyDimens.Space8),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}

/** 주 버튼(채움)과 보조 버튼(외곽선). Mobilekit .btn-lg 48dp, 반경 Hopper --radius-md 8dp. */
@Composable
fun PrimaryButton(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true) {
    val shape = RoundedCornerShape(JourneyDimens.RadiusButton)
    Box(
        modifier
            .fillMaxWidth()
            .height(JourneyDimens.ButtonLargeHeight)
            .clip(shape)
            .background(if (enabled) JourneyColors.Primary else JourneyColors.Primary.copy(alpha = 0.5f))
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Text(text, style = MaterialTheme.typography.titleSmall, color = JourneyColors.OnPrimary)
    }
}

@Composable
fun OutlineButton(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true) {
    val shape = RoundedCornerShape(JourneyDimens.RadiusButton)
    val color = if (enabled) JourneyColors.Primary else JourneyColors.Primary.copy(alpha = 0.5f)
    Box(
        modifier
            .fillMaxWidth()
            .height(JourneyDimens.ButtonLargeHeight)
            .border(BorderStroke(1.dp, color), shape)
            .clip(shape)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Text(text, style = MaterialTheme.typography.titleSmall, color = color)
    }
}

/** 작은 텍스트 버튼(Mobilekit .btn-text-primary, 40dp). */
@Composable
fun TextAction(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, color: Color = JourneyColors.Primary) {
    Box(
        modifier
            .heightIn(min = JourneyDimens.ButtonHeight)
            .clip(RoundedCornerShape(JourneyDimens.RadiusButton))
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 12.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(text, style = MaterialTheme.typography.labelLarge, color = color)
    }
}

/** 목록 구역 제목(Mobilekit .listview-title: 13sp 500, 7dp/16dp 여백). */
@Composable
fun ListTitle(text: String, modifier: Modifier = Modifier, trailing: @Composable (() -> Unit)? = null) {
    Row(
        modifier.fillMaxWidth().padding(horizontal = JourneyDimens.Gutter, vertical = 7.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(text, style = MaterialTheme.typography.labelLarge, color = JourneyColors.TextBody, modifier = Modifier.weight(1f))
        trailing?.invoke()
    }
}

/** 목록 행(Mobilekit .listview > li: 최소 50dp, 8dp/16dp 여백, 아래 1px 선). */
@Composable
fun ListRow(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    onClick: (() -> Unit)? = null,
    showDivider: Boolean = true,
    trailing: @Composable (() -> Unit)? = null,
) {
    Column(modifier.fillMaxWidth().background(JourneyColors.White)) {
        Row(
            Modifier
                .fillMaxWidth()
                .heightIn(min = JourneyDimens.ListItemMinHeight)
                .then(if (onClick != null) Modifier.clickable(onClick = onClick) else Modifier)
                .padding(horizontal = JourneyDimens.Gutter, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f)) {
                Text(title, style = MaterialTheme.typography.bodyLarge, color = JourneyColors.Text)
                if (subtitle != null) {
                    Text(subtitle, style = MaterialTheme.typography.bodyMedium, color = JourneyColors.Caption)
                }
            }
            trailing?.invoke()
        }
        if (showDivider) HorizontalDivider(thickness = JourneyDimens.Hairline, color = JourneyColors.Line)
    }
}

/** 토글(Mobilekit .form-switch): 56x30dp, 꺼짐은 선 색 바탕, 켜짐은 주 색 바탕, 24dp 흰 손잡이. */
@Composable
fun JourneySwitch(checked: Boolean, onChange: (Boolean) -> Unit, enabled: Boolean = true, label: String) {
    val track = if (checked) JourneyColors.Primary else JourneyColors.Line
    Box(
        Modifier
            .size(width = 56.dp, height = 30.dp)
            .clip(RoundedCornerShape(100.dp))
            .background(if (enabled) track else track.copy(alpha = 0.5f))
            .border(BorderStroke(1.dp, if (checked) JourneyColors.Primary else JourneyColors.Gray20), RoundedCornerShape(100.dp))
            .clickable(enabled = enabled, role = Role.Switch) { onChange(!checked) }
            .semantics { contentDescription = label },
    ) {
        Box(
            Modifier
                .padding(start = if (checked) 28.dp else 4.dp, top = 3.dp)
                .size(24.dp)
                .background(if (checked) JourneyColors.OnPrimary else JourneyColors.SwitchThumbOff, CircleShape),
        )
    }
}

enum class Tone { NEUTRAL, ACTIVE, SUCCESS, WARNING, DANGER }

/** 상태 배지(Hopper 상태 토큰: 확정 초록, 지연 주황, 경고 빨강, 활성 파랑). */
@Composable
fun Badge(text: String, tone: Tone, modifier: Modifier = Modifier) {
    val (fg, bg) = when (tone) {
        Tone.NEUTRAL -> JourneyColors.TextBody to JourneyColors.Gray05
        Tone.ACTIVE -> JourneyColors.Primary to JourneyColors.PrimaryTint
        Tone.SUCCESS -> JourneyColors.Success to JourneyColors.SuccessTint
        Tone.WARNING -> JourneyColors.Warning to JourneyColors.WarningTint
        Tone.DANGER -> JourneyColors.OnPrimary to JourneyColors.Danger
    }
    Text(
        text,
        style = MaterialTheme.typography.labelMedium,
        color = fg,
        modifier = modifier
            .background(bg, RoundedCornerShape(JourneyDimens.RadiusPill))
            .padding(horizontal = 8.dp, vertical = 2.dp),
    )
}

/** 상단 안내 띠(오프라인·오류). 1px 아래 선, 보조 지면. */
@Composable
fun NoticeBar(text: String, tone: Tone = Tone.NEUTRAL, action: Pair<String, () -> Unit>? = null) {
    val (fg, bg) = when (tone) {
        Tone.WARNING -> JourneyColors.Warning to JourneyColors.WarningTint
        Tone.ACTIVE -> JourneyColors.Primary to JourneyColors.PrimaryTint
        Tone.DANGER -> JourneyColors.Danger to JourneyColors.Gray05
        else -> JourneyColors.TextBody to JourneyColors.Gray05
    }
    Column(Modifier.fillMaxWidth().background(bg)) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = JourneyDimens.Gutter, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(text, style = MaterialTheme.typography.bodyMedium, color = fg, modifier = Modifier.weight(1f))
            if (action != null) TextAction(action.first, action.second, color = fg)
        }
        HorizontalDivider(thickness = JourneyDimens.Hairline, color = JourneyColors.Line)
    }
}

/**
 * 인셋 모달 바텀시트(Mobilekit .offcanvas.action-sheet.inset): 좌·우·하단 16dp 여백, 반경 16dp,
 * 머리는 가운데 13sp 500 제목과 오른쪽 닫기, 아래 1px 선, 본문 20dp/16dp 여백.
 */
@Composable
fun InsetSheet(title: String, onDismiss: () -> Unit, content: @Composable () -> Unit) {
    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    ) {
        Box(Modifier.fillMaxWidth().navigationBarsPadding(), contentAlignment = Alignment.BottomCenter) {
            Column(
                Modifier
                    .padding(start = JourneyDimens.SheetInset, end = JourneyDimens.SheetInset, bottom = JourneyDimens.SheetInset)
                    .fillMaxWidth()
                    .background(JourneyColors.White, RoundedCornerShape(JourneyDimens.RadiusSheet)),
            ) {
                Box(Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 2.dp)) {
                    Text(
                        title,
                        style = MaterialTheme.typography.labelLarge,
                        color = JourneyColors.Text,
                        textAlign = TextAlign.Center,
                        modifier = Modifier.align(Alignment.Center).padding(vertical = 6.dp),
                    )
                    Box(
                        Modifier
                            .align(Alignment.CenterEnd)
                            .size(width = 48.dp, height = 32.dp)
                            .clickable(role = Role.Button, onClick = onDismiss)
                            .semantics { contentDescription = "닫기" },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(Icons.Outlined.Close, contentDescription = null, tint = JourneyColors.Caption, modifier = Modifier.size(20.dp))
                    }
                }
                HorizontalDivider(thickness = JourneyDimens.Hairline, color = JourneyColors.Line)
                Box(Modifier.heightIn(max = 460.dp)) { content() }
            }
        }
    }
}

/**
 * 입력 칸(Mobilekit .form-group.boxed): 위아래 8dp, 11sp 500 라벨과 8dp 간격,
 * 높이 42dp·반경 6dp·1px 선 상자, 왼쪽 16dp 안쪽 여백, 초점이면 선이 주 색.
 */
@Composable
fun BoxedField(
    label: String,
    value: String,
    onChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    placeholder: String? = null,
    keyboardType: KeyboardType = KeyboardType.Text,
) {
    var focused by remember { mutableStateOf(false) }
    Column(modifier.fillMaxWidth().padding(vertical = JourneyDimens.FieldGroupPadding)) {
        Text(label, style = MaterialTheme.typography.labelMedium, color = JourneyColors.Text)
        Spacer(Modifier.height(JourneyDimens.FieldLabelGap))
        BasicTextField(
            value = value,
            onValueChange = onChange,
            singleLine = true,
            textStyle = MaterialTheme.typography.bodyLarge.copy(color = JourneyColors.Text),
            keyboardOptions = KeyboardOptions(keyboardType = keyboardType),
            cursorBrush = SolidColor(JourneyColors.Primary),
            modifier = Modifier
                .fillMaxWidth()
                .height(JourneyDimens.FieldHeight)
                .onFocusChanged { focused = it.isFocused }
                .semantics { contentDescription = label },
            decorationBox = { inner ->
                Box(
                    Modifier
                        .fillMaxWidth()
                        .height(JourneyDimens.FieldHeight)
                        .background(JourneyColors.White, RoundedCornerShape(JourneyDimens.FieldRadius))
                        .border(
                            BorderStroke(JourneyDimens.Hairline, if (focused) JourneyColors.Primary else JourneyColors.Line),
                            RoundedCornerShape(JourneyDimens.FieldRadius),
                        )
                        .padding(start = JourneyDimens.FieldPaddingStart, end = JourneyDimens.FieldPaddingStart),
                    contentAlignment = Alignment.CenterStart,
                ) {
                    if (value.isEmpty() && placeholder != null) {
                        Text(placeholder, style = MaterialTheme.typography.bodyLarge, color = JourneyColors.Caption)
                    }
                    inner()
                }
            },
        )
    }
}
