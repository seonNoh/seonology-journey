package com.seonology.journey.ui.screens

import android.Manifest
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.seonology.journey.BuildConfig
import com.seonology.journey.api.model.CalendarListEntry
import com.seonology.journey.api.model.Checklist
import com.seonology.journey.api.model.ChecklistGroup
import com.seonology.journey.api.model.ExpensePage
import com.seonology.journey.api.model.FailedJob
import com.seonology.journey.api.model.Me
import com.seonology.journey.api.model.Trip
import com.seonology.journey.auth.AuthManager
import com.seonology.journey.data.remote.ApiFailure
import com.seonology.journey.location.LocationPermissions
import com.seonology.journey.notify.Notifier
import com.seonology.journey.ui.components.Badge
import com.seonology.journey.ui.components.ListRow
import com.seonology.journey.ui.components.JourneySwitch
import com.seonology.journey.ui.components.ListTitle
import com.seonology.journey.ui.components.NoticeBar
import com.seonology.journey.ui.components.Pill
import com.seonology.journey.ui.components.PillRow
import com.seonology.journey.ui.components.TextAction
import com.seonology.journey.ui.components.Tone
import com.seonology.journey.ui.theme.JourneyColors
import com.seonology.journey.ui.theme.JourneyDimens
import com.seonology.journey.ui.theme.MonoBody
import com.seonology.journey.ui.theme.ThemeMode
import com.seonology.journey.ui.theme.ThemeModeStore
import java.text.NumberFormat
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

private fun ChecklistGroup.label() = when (this) {
    ChecklistGroup.PACKING -> "준비물"
    ChecklistGroup.BOOKING -> "예약"
    ChecklistGroup.TODO -> "할 일"
    ChecklistGroup.SHOPPING -> "쇼핑"
}

/** 대상 캘린더로 고를 수 있는 Google 캘린더 접근 권한. */
private val WRITABLE_ROLES = setOf("owner", "writer")

/** 서버 아웃박스 작업 이름을 화면 문구로 바꾼다. 모르는 이름은 그대로 보인다. */
private fun jobLabel(jobType: String) = when (jobType) {
    "media.extract_exif" -> "사진 촬영 정보 읽기"
    "media.analyze" -> "사진 AI 분석"
    "media.curate_album", "media.curate_result" -> "앨범 하이라이트 선별"
    "media.delete_objects" -> "원본 파일 삭제"
    "calendar.sync_card" -> "캘린더 일정 동기화"
    "calendar.move_event" -> "캘린더 일정 옮기기"
    "calendar.finish_transition" -> "대상 캘린더 전환"
    "push.context_alert" -> "기기 알림 보내기"
    else -> jobType
}

private fun FailedJob.Reason.label() = when (this) {
    FailedJob.Reason.PROVIDER_UNAVAILABLE -> "외부 서비스 연결 실패"
    FailedJob.Reason.RATE_LIMITED -> "요청 한도 초과"
    FailedJob.Reason.DEADLINE_EXCEEDED -> "시간 초과"
    FailedJob.Reason.VALIDATION_FAILED -> "입력값 오류"
    FailedJob.Reason.WORKER_LEASE_EXPIRED -> "작업 중단"
    FailedJob.Reason.JOB_FAILED -> "처리 실패"
}

/**
 * 설정·연동(설계서 8.3): Google 캘린더 연결·대상 캘린더·기본 알람, 지출 요약(JPY/KRW), 체크리스트,
 * 위치·알림 권한, 오프라인 동기화 상태. Mobilekit 목록(.listview) 구성.
 */
@Composable
fun SettingsScreen(
    me: Me?,
    trip: Trip?,
    expenses: ExpensePage?,
    checklists: List<Checklist>,
    calendars: List<CalendarListEntry>,
    failedJobs: List<FailedJob>,
    pushAvailable: Boolean,
    failure: ApiFailure?,
    lastSyncedAt: Long?,
    syncing: Boolean,
    onLoad: () -> Unit,
    onToggleChecklist: (Checklist) -> Unit,
    onSyncCalendar: () -> Unit,
    onPatchCalendar: (targetCalendarId: String?, syncEnabled: Boolean?) -> Unit,
    onRetryJob: (FailedJob) -> Unit,
    onRefresh: () -> Unit,
    onSignOut: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    var permissionTick by remember { mutableIntStateOf(0) }
    val permissionLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        permissionTick++
    }
    LaunchedEffect(trip?.id, me?.calendarConnection) { onLoad() }

    Column(modifier.fillMaxSize().background(JourneyColors.Gray05).verticalScroll(rememberScrollState())) {
        if (failure != null) NoticeBar("일부 항목을 불러오지 못했습니다(오프라인)", Tone.WARNING)

        ListTitle("계정")
        ListRow(
            title = me?.displayName ?: "-",
            subtitle = me?.username?.value,
            trailing = { TextAction("로그아웃", onSignOut, color = JourneyColors.Danger) },
        )

        ListTitle("화면 모드")
        PillRow(Modifier.background(JourneyColors.White)) {
            listOf(ThemeMode.SYSTEM to "기기 설정", ThemeMode.LIGHT to "라이트", ThemeMode.DARK to "다크").forEach { (mode, label) ->
                Pill(label, selected = ThemeModeStore.mode == mode, onClick = { ThemeModeStore.set(context, mode) })
            }
        }

        ListTitle("Google 캘린더")
        val connection = me?.calendarConnection
        if (connection == null) {
            ListRow(
                title = "연결되지 않음",
                subtitle = "연결은 웹 설정 화면에서 합니다",
                trailing = { TextAction("웹에서 연결", { AuthManager.openInCustomTab(context, "${BuildConfig.WEB_BASE}/settings") }) },
            )
        } else {
            ListRow(
                title = connection.googleEmail,
                subtitle = "대상 캘린더 ${calendars.firstOrNull { it.id == connection.targetCalendarId }?.summary ?: connection.targetCalendarId}",
            )
            ListRow(
                title = "동기화",
                subtitle = "일정 카드를 대상 캘린더에 씁니다",
                trailing = {
                    JourneySwitch(connection.syncEnabled, { onPatchCalendar(null, it) }, label = "캘린더 동기화")
                },
            )
            calendars.forEach { cal ->
                // 쓰기 권한이 없는 캘린더는 대상으로 고를 수 없다(서버도 거절한다).
                val writable = cal.accessRole == null || cal.accessRole in WRITABLE_ROLES
                val target = cal.id == connection.targetCalendarId
                ListRow(
                    title = cal.summary,
                    subtitle = listOfNotNull(
                        if (cal.primary) "기본" else null,
                        cal.timezone,
                        if (!writable) "읽기 전용" else null,
                    ).joinToString(" · ").ifEmpty { null },
                    onClick = if (!target && writable) ({ onPatchCalendar(cal.id, null) }) else null,
                    trailing = {
                        when {
                            target -> Badge("대상", Tone.ACTIVE)
                            writable -> TextAction("대상으로", { onPatchCalendar(cal.id, null) })
                        }
                    },
                )
            }
            ListRow(
                title = "이 여정 다시 동기화",
                onClick = onSyncCalendar,
                trailing = { TextAction("실행", onSyncCalendar) },
            )
        }
        ListRow(title = "기본 알람", subtitle = "항공 180분 · 철도 60분 · 숙소 체크인 60분 · 일정·식사 30분 전", showDivider = false)

        ListTitle("실패 작업")
        if (trip == null) {
            ListRow(title = "여정을 고르면 표시합니다", showDivider = false)
        } else if (failedJobs.isEmpty()) {
            ListRow(title = "실패한 작업이 없습니다", showDivider = false)
        }
        failedJobs.forEach { job ->
            ListRow(
                title = jobLabel(job.jobType),
                subtitle = listOfNotNull(
                    job.reason.label(),
                    "시도 ${job.attempts}회",
                    runCatching {
                        DateTimeFormatter.ofPattern("M.d HH:mm").withZone(ZoneId.systemDefault()).format(Instant.parse(job.updatedAt))
                    }.getOrNull(),
                ).joinToString(" · "),
                trailing = { TextAction("재시도", { onRetryJob(job) }) },
            )
        }

        ListTitle("지출 요약")
        val fmt = remember { NumberFormat.getNumberInstance(Locale.KOREA) }
        if (expenses == null) {
            ListRow(title = "불러오지 못했습니다", showDivider = false)
        } else {
            ListRow(title = "JPY", trailing = { Text("¥ ${fmt.format(expenses.totals.JPY)}", style = MonoBody, color = JourneyColors.Text) })
            ListRow(title = "KRW", trailing = { Text("₩ ${fmt.format(expenses.totals.KRW)}", style = MonoBody, color = JourneyColors.Text) })
            ListRow(title = "기록 ${expenses.items.size}건", showDivider = false)
        }

        ListTitle("체크리스트")
        if (checklists.isEmpty()) ListRow(title = "항목이 없습니다", showDivider = false)
        checklists.groupBy { it.groupName }.forEach { (group, list) ->
            list.sortedBy { it.sortOrder }.forEach { item ->
                ListRow(
                    title = item.title,
                    subtitle = group.label(),
                    onClick = { onToggleChecklist(item) },
                    trailing = { CheckMark(item.isChecked) },
                )
            }
        }

        ListTitle("위치·알림")
        key(permissionTick) {
            val fine = LocationPermissions.hasFine(context)
            val background = LocationPermissions.hasBackground(context)
            ListRow(
                title = "현재 위치",
                subtitle = "주변 지도·출발 알림에 씁니다",
                trailing = {
                    if (fine) {
                        Badge("허용", Tone.SUCCESS)
                    } else {
                        TextAction("허용", {
                            permissionLauncher.launch(arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION))
                        })
                    }
                },
            )
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                ListRow(
                    title = "항상 허용",
                    subtitle = "앱을 닫아도 방문 예정 장소에 가까워지면 알립니다",
                    trailing = {
                        if (background) {
                            Badge("허용", Tone.SUCCESS)
                        } else {
                            TextAction("허용", {
                                permissionLauncher.launch(arrayOf(Manifest.permission.ACCESS_BACKGROUND_LOCATION))
                            })
                        }
                    },
                )
            }
            ListRow(
                title = "알림",
                trailing = {
                    if (Notifier.canPost(context)) {
                        Badge("허용", Tone.SUCCESS)
                    } else if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                        TextAction("허용", { permissionLauncher.launch(arrayOf(Manifest.permission.POST_NOTIFICATIONS)) })
                    }
                },
            )
            ListRow(
                title = "푸시",
                subtitle = if (pushAvailable) "FCM 수신 켜짐" else "FCM 설정이 없는 빌드라 꺼져 있습니다",
                showDivider = false,
            )
        }

        ListTitle("오프라인 열람")
        ListRow(
            title = "마지막 동기화",
            subtitle = lastSyncedAt?.let {
                DateTimeFormatter.ofPattern("M.d HH:mm").withZone(ZoneId.systemDefault()).format(Instant.ofEpochMilli(it))
            } ?: "아직 없음",
            trailing = { TextAction(if (syncing) "동기화 중" else "지금 동기화", onRefresh) },
            showDivider = false,
        )
        Spacer(Modifier.height(JourneyDimens.Space48))
    }
}

/** 체크 표시(Mobilekit .form-check): 22dp 원, 꺼짐은 1px 선, 켜짐은 주 색 채움과 흰 체크. */
@Composable
private fun CheckMark(checked: Boolean) {
    Box(
        Modifier
            .size(22.dp)
            .then(
                if (checked) {
                    Modifier.background(JourneyColors.Primary, CircleShape)
                } else {
                    Modifier.border(BorderStroke(1.dp, JourneyColors.Line), CircleShape)
                },
            ),
        contentAlignment = Alignment.Center,
    ) {
        if (checked) Icon(Icons.Outlined.Check, contentDescription = "완료", tint = JourneyColors.OnPrimary, modifier = Modifier.size(16.dp))
    }
}
