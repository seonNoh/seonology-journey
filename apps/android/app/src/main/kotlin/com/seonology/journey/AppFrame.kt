package com.seonology.journey

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.adaptive.currentWindowAdaptiveInfoV2
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.core.designsystem.CaptureAction
import com.seonology.journey.core.designsystem.CaptureFab
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyNavBar
import com.seonology.journey.core.designsystem.JourneyNavItem
import com.seonology.journey.core.designsystem.JourneyNavRail
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.designsystem.SyncBadge
import com.seonology.journey.core.designsystem.SyncBadgeState
import com.seonology.journey.feature.media.GalleryKey
import com.seonology.journey.feature.settings.SettingsKey
import com.seonology.journey.feature.today.TodayKey
import com.seonology.journey.feature.today.R as TodayR

/** 화면이 비워 둘 아래쪽. [floating]이면 떠 있는 메뉴와 기록 버튼의 높이이고, 아니면 시스템 탐색 막대의 높이이다. */
data class FrameSpace(val bottom: Dp, val floating: Boolean)

/**
 * 메뉴와 기록 버튼. 600dp 미만은 아래에 떠 있는 막대, 그 이상은 왼쪽 메뉴이고 840dp부터 이름을 함께 쓴다.
 * 아래 막대에는 다섯 칸만 들어가므로 설정을 빼고, 설정을 보는 동안에는 그 화면을 여는 오늘을 고른 것으로 표시한다. [hidden]의 메뉴는 숨긴다.
 * [fullScreen]이면(촬영) 둘 다 숨긴다. 기록 버튼을 길게 누르면 [onLongCapture]를 바로 실행한다.
 */
@Composable
fun AppFrame(
    selected: AppTab,
    onSelect: (AppTab) -> Unit,
    actions: List<CaptureAction>,
    modifier: Modifier = Modifier,
    onLongCapture: (() -> Unit)? = null,
    fullScreen: Boolean = false,
    hidden: Set<AppTab> = emptySet(),
    snackbar: SnackbarHostState = remember { SnackbarHostState() },
    content: @Composable (FrameSpace) -> Unit,
) {
    val window = currentWindowAdaptiveInfoV2().windowSizeClass
    val rail = window.isWidthAtLeastBreakpoint(600)
    val density = LocalDensity.current
    val typing = WindowInsets.ime.getBottom(density) > 0
    val items = AppTab.entries.filter { it !in hidden && (rail || it != AppTab.SETTINGS) }.map { JourneyNavItem(it.name, stringResource(it.label), it.icon) }
    fun select(item: JourneyNavItem) = onSelect(AppTab.valueOf(item.key))
    val capture = @Composable { place: Modifier ->
        CaptureFab(actions, place, onLongClickLabel = stringResource(R.string.capture_receipt).takeIf { onLongCapture != null }, onLongClick = onLongCapture)
    }
    var floatingHeight by remember { mutableIntStateOf(0) }

    Row(modifier.fillMaxSize().background(JourneyTheme.colors.bg)) {
        if (rail && !fullScreen) {
            MenuText {
                JourneyNavRail(
                    items, selected.name, ::select,
                    Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Start + WindowInsetsSides.Vertical)),
                    wide = window.isWidthAtLeastBreakpoint(840),
                    header = { CompositionLocalProvider(LocalDensity provides density) { capture(Modifier) } },
                )
            }
        }
        val beside = if (rail && !fullScreen) Modifier.consumeWindowInsets(WindowInsets.safeDrawing.only(WindowInsetsSides.Start)) else Modifier
        Box(Modifier.weight(1f).then(beside)) {
            val bar = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()
            val space = if (rail) FrameSpace(bar, floating = false) else FrameSpace(with(density) { floatingHeight.toDp() }, floating = true)
            // 글자를 입력하는 동안에는 메뉴를 숨겨 입력 칸을 가리지 않는다.
            content(if (typing) FrameSpace(0.dp, floating = false) else space)
            if (!rail && !fullScreen && !typing) {
                Column(
                    Modifier.align(Alignment.BottomCenter).onSizeChanged { floatingHeight = it.height }
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom))
                        .fillMaxWidth().padding(start = JourneySpace.page, end = JourneySpace.page, bottom = 16.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    capture(Modifier.align(Alignment.End))
                    MenuText { JourneyNavBar(items, (if (selected == AppTab.SETTINGS) AppTab.TODAY else selected).name, ::select) }
                }
            }
            JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottom = space.bottom))
        }
    }
}

/**
 * 메뉴 이름의 글자는 150%까지만 키운다. 다섯 칸으로 나눈 막대의 한 칸은 글자 자리가 58dp이고,
 * 세 글자인 「가계부」와 「家計簿」는 150%에서 54dp, 200%에서 72dp이다.
 */
@Composable
private fun MenuText(content: @Composable () -> Unit) {
    val density = LocalDensity.current
    CompositionLocalProvider(LocalDensity provides Density(density.density, minOf(density.fontScale, MENU_FONT_SCALE)), content = content)
}

private const val MENU_FONT_SCALE = 1.5f

/**
 * 화면 하나를 안전 영역 안에 놓고, 화면이 스스로 보여 주지 않는 상태를 위에 표시한다.
 * 촬영은 화면 전체를 쓰고, 사진은 아래 가장자리까지 그린다. [gate]를 주면 가계부 잠금을 적용한다.
 */
@Composable
fun ScreenFrame(key: NavKey, space: FrameSpace, notice: AppNotice, onLogin: () -> Unit, gate: LedgerGate? = null, content: @Composable () -> Unit) {
    if (key.fullScreen) return content()
    val edge = space.floating || (key is GalleryKey && space.bottom > 0.dp)
    val sides = WindowInsetsSides.Horizontal + if (edge) WindowInsetsSides.Top else WindowInsetsSides.Vertical
    Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing.only(sides))) {
        if (key !is TodayKey) Notices(notice, network = key is GalleryKey || key is SettingsKey, onLogin)
        CompositionLocalProvider(LocalFloatingSpace provides if (space.floating) space.bottom else 0.dp) {
            Box(Modifier.weight(1f)) { if (gate == null) content() else LedgerGuard(key, gate, content) }
        }
    }
}

/** 오늘 화면과 여행 화면은 연결과 전송 상태를 직접 보여 준다. 그런 화면에서는 [network]를 끄고 로그인 만료만 알린다. */
@Composable
private fun Notices(notice: AppNotice, network: Boolean, onLogin: () -> Unit) {
    val offline = network && !notice.online
    val waiting = if (network && notice.online) notice.waiting else 0
    val problems = if (network) notice.problems else 0
    if (!notice.reauth && !offline && waiting == 0 && problems == 0) return
    Column(
        Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (notice.reauth) {
            JourneyCard(Modifier.fillMaxWidth(), padded = false) {
                ListRow(stringResource(TodayR.string.today_reauth_title), icon = JourneyIcons.Login, onClick = onLogin)
            }
        }
        if (offline) OfflineBanner(waiting = notice.waiting)
        if (waiting > 0 || problems > 0) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                if (waiting > 0) SyncBadge(SyncBadgeState.Pending, count = waiting)
                if (problems > 0) SyncBadge(SyncBadgeState.Attention, count = problems)
            }
        }
    }
}
