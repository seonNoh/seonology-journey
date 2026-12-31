package com.seonology.journey.core.designsystem

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 부품을 세 장에 나눠 [Devices.ALL]의 모든 조합으로 찍는다. 자료는 모두 지어낸 값이다. */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class ComponentsScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private fun say(korean: String, japanese: String) = if (device.japanese) japanese else korean

    private fun shoot(name: String, content: @Composable () -> Unit) {
        compose.setContent { JourneyTestContent(device.fontScale, content) }
        compose.onRoot().captureScreen("$name-$device")
        compose.assertNoClippedText()
    }

    @Composable
    private fun Page(content: @Composable ColumnScope.() -> Unit) {
        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
            content = content,
        )
    }

    @Test
    fun lists() = shoot("lists") {
        Page {
            SectionHeader(say("다가오는 여행", "今後の旅行"), actionLabel = say("모두 보기", "すべて見る"), onAction = {})
            JourneyCard(Modifier.fillMaxWidth(), padded = false) {
                ListRow(
                    say("점심 식사", "ランチ"),
                    subtitle = say("12:30 역 앞", "12:30 駅前"),
                    icon = JourneyIcons.Food,
                    trailing = { AmountText(Money(3_482, "JPY")) },
                    onClick = {},
                )
                ListRow(
                    say("환불", "返金"),
                    subtitle = say("어제", "昨日"),
                    icon = JourneyIcons.Receipt,
                    trailing = { AmountText(Money(48_000, "KRW"), income = true) },
                    selected = true,
                    onClick = {},
                )
                ListRow(say("준비물", "持ち物"), trailing = { JourneyIcon(JourneyIcons.ChevronRight, null) })
            }
            Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                JourneyChip(say("전체", "すべて"), selected = true, onClick = {})
                JourneyChip(say("사진", "写真"), selected = false, onClick = {}, icon = JourneyIcons.Image)
                JourneyChip(say("동영상", "動画"), selected = false, onClick = {})
            }
            Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                JourneyButton(stringResource(R.string.action_save), onClick = {})
                JourneyButton(stringResource(R.string.action_cancel), onClick = {}, style = JourneyButtonStyle.Secondary)
                JourneyButton(stringResource(R.string.action_delete), onClick = {}, style = JourneyButtonStyle.Danger)
            }
        }
    }

    @Test
    fun status() = shoot("status") {
        Page {
            OfflineBanner(waiting = 3)
            AmountText(Money(1_234_567, "JPY"), Modifier.fillMaxWidth(), style = JourneyType.display)
            Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                AmountText(Money(12_000, "JPY"), approximate = true)
                AmountText(Money(12_000, "JPY"), hidden = true)
            }
            ProgressBar(0.62f, say("준비물", "持ち物"), say("8개 중 5개", "8個中5個"))
            ProgressBar(1f, say("저장 공간", "保存容量"), say("남은 공간 없음", "空き容量なし"), tone = ProgressTone.Error)
            ProgressRing(0.4f, say("사진 올리기", "写真のアップロード"), say("40%, 6장 남음", "40%、残り6枚"))
            Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                SyncBadge(SyncBadgeState.Pending, count = 3)
                SyncBadge(SyncBadgeState.Sending)
                SyncBadge(SyncBadgeState.Attention, count = 1)
            }
            Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                StatusPill(say("예약함", "予約済み"), tone = StatusTone.Success, icon = JourneyIcons.CheckCircle)
                StatusPill(say("미확정", "未確定"), tone = StatusTone.Warning)
                StatusPill(say("여행 중", "旅行中"), tone = StatusTone.Brand)
            }
        }
    }

    @Test
    fun navigation() = shoot("navigation") {
        val items = listOf(
            JourneyNavItem("today", stringResource(R.string.nav_today), JourneyIcons.Today),
            JourneyNavItem("trips", stringResource(R.string.nav_trips), JourneyIcons.Trips),
            JourneyNavItem("photos", stringResource(R.string.nav_photos), JourneyIcons.Photos),
            JourneyNavItem("settings", stringResource(R.string.nav_settings), JourneyIcons.Settings),
        )
        val actions = listOf(CaptureAction("photos", stringResource(R.string.capture_photos), JourneyIcons.Upload) {})
        val empty: @Composable () -> Unit = {
            EmptyState(
                say("여행이 없습니다", "旅行がありません"),
                description = say("첫 여행을 만들어 보세요", "最初の旅行を作ってみましょう"),
                icon = JourneyIcons.Trips,
                actionLabel = stringResource(R.string.action_add),
                onAction = {},
            )
        }
        if (device.unfolded) {
            Row(Modifier.fillMaxSize()) {
                JourneyNavRail(items, "trips", onSelect = {})
                JourneyNavRail(items, "trips", onSelect = {}, wide = true)
                Box(Modifier.weight(1f).padding(16.dp)) {
                    empty()
                    CaptureFab(actions, Modifier.align(Alignment.BottomEnd))
                }
            }
        } else {
            Box(Modifier.fillMaxSize().padding(16.dp)) {
                empty()
                Column(Modifier.align(Alignment.BottomCenter), verticalArrangement = Arrangement.spacedBy(16.dp)) {
                    CaptureFab(actions, Modifier.align(Alignment.End))
                    JourneySnackbar(say("일정을 삭제했습니다", "予定を削除しました"), actionLabel = stringResource(R.string.action_undo))
                    JourneyNavBar(items, "today", onSelect = {}, modifier = Modifier.align(Alignment.CenterHorizontally))
                }
            }
        }
    }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun devices(): List<Array<Any>> = Devices.ALL.map { arrayOf<Any>(it) }
    }
}
