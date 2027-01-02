package com.seonology.journey.feature.settings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Text
import androidx.compose.material3.TimePicker
import androidx.compose.material3.rememberTimePickerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.designsystem.ConfirmDialog
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.model.TimeText
import java.time.LocalTime
import com.seonology.journey.core.designsystem.R as Design

/** 버튼을 위에서 아래로 쌓는 창. 글자가 길거나 커도 버튼이 잘리지 않는다. */
@Composable
private fun StackedDialog(
    title: String,
    message: @Composable () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    buttons: @Composable () -> Unit,
) {
    val c = JourneyTheme.colors
    AlertDialog(
        onDismissRequest = onDismiss,
        confirmButton = { Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) { buttons() } },
        modifier = modifier,
        title = { Text(title, style = JourneyType.title) },
        text = { Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) { message() } },
        shape = JourneyShape.card,
        containerColor = c.bgRaised,
        titleContentColor = c.text,
        textContentColor = c.textSub,
        tonalElevation = 0.dp,
    )
}

@Composable
private fun Counts(unsent: Unsent) {
    val c = JourneyTheme.colors
    if (unsent.allChanges > 0) Text(stringResource(R.string.signout_unsent_changes, unsent.allChanges), color = c.text, style = JourneyType.bodyStrong)
    if (unsent.allUploads > 0) Text(stringResource(R.string.signout_unsent_uploads, unsent.allUploads), color = c.text, style = JourneyType.bodyStrong)
    if (unsent.allReceipts > 0) Text(stringResource(R.string.signout_unsent_receipts, unsent.allReceipts), color = c.text, style = JourneyType.bodyStrong)
    if (unsent.allVisits > 0) Text(stringResource(R.string.signout_unsent_visits, unsent.allVisits), color = c.text, style = JourneyType.bodyStrong)
    if (unsent.allTracks > 0) Text(stringResource(R.string.signout_unsent_tracks, unsent.allTracks), color = c.text, style = JourneyType.bodyStrong)
}

/** 보내지 않은 변경, 사진, 영수증, 지난 방문, 이동 경로가 있으면 건수를 보여 주고 「보낸 뒤 로그아웃」과 「버리고 로그아웃」에서 고르게 한다. */
@Composable
internal fun SignOutDialog(state: SignOutState, actions: SettingsActions) {
    val cancel = @Composable {
        JourneyButton(
            stringResource(Design.string.action_cancel), actions::closeSignOut,
            Modifier.fillMaxWidth().testTag("signout-cancel"), JourneyButtonStyle.Secondary,
        )
    }
    when (state) {
        SignOutState.Confirm -> ConfirmDialog(
            title = stringResource(R.string.signout_title),
            confirmLabel = stringResource(R.string.signout),
            onConfirm = actions::signOut,
            onDismiss = actions::closeSignOut,
            message = stringResource(R.string.signout_message),
            destructive = true,
        )

        is SignOutState.Choose -> StackedDialog(
            stringResource(R.string.signout_unsent_title),
            message = {
                Counts(state.unsent)
                val stuck = state.unsent.stuck
                val problem = when (state.problem) {
                    SendProblem.Offline -> stringResource(R.string.signout_offline)
                    SendProblem.LoginExpired -> stringResource(R.string.signout_login_expired)
                    SendProblem.Blocked, null -> null
                }
                if (problem != null) Text(problem, color = JourneyTheme.colors.error, style = JourneyType.body)
                if (stuck > 0) Text(stringResource(R.string.signout_blocked, stuck), style = JourneyType.body)
                Text(stringResource(R.string.signout_unsent_message), style = JourneyType.body)
            },
            onDismiss = actions::closeSignOut,
            modifier = Modifier.testTag("signout-dialog"),
        ) {
            if (state.unsent.sendable > 0) {
                JourneyButton(stringResource(R.string.signout_send), actions::sendThenSignOut, Modifier.fillMaxWidth().testTag("signout-send"))
            }
            JourneyButton(
                stringResource(R.string.signout_discard), actions::signOut, Modifier.fillMaxWidth().testTag("signout-discard"), JourneyButtonStyle.Danger,
            )
            cancel()
        }

        is SignOutState.Sending -> StackedDialog(
            stringResource(R.string.signout_sending),
            message = {
                Counts(state.unsent)
                Text(stringResource(R.string.signout_sending_message), style = JourneyType.body)
            },
            onDismiss = actions::closeSignOut,
            modifier = Modifier.testTag("signout-dialog"),
        ) { cancel() }

        SignOutState.Finishing -> StackedDialog(stringResource(R.string.signout_finishing), message = {}, onDismiss = {}) {}
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun TimeDialog(title: String, initial: LocalTime, other: LocalTime, onDismiss: () -> Unit, onConfirm: (LocalTime) -> Unit) {
    val picker = rememberTimePickerState(initial.hour, initial.minute, is24Hour = true)
    val chosen = LocalTime.of(picker.hour, picker.minute)
    StackedDialog(
        title,
        message = {
            Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) { TimePicker(picker) }
            if (chosen == other) Text(stringResource(R.string.notify_quiet_same), color = JourneyTheme.colors.error, style = JourneyType.sub)
        },
        onDismiss = onDismiss,
    ) {
        JourneyButton(
            stringResource(Design.string.action_save), { onConfirm(chosen) }, Modifier.fillMaxWidth().testTag("time-save"), enabled = chosen != other,
        )
        JourneyButton(stringResource(Design.string.action_cancel), onDismiss, Modifier.fillMaxWidth(), JourneyButtonStyle.Secondary)
    }
}

@Composable
internal fun TripSheet(trips: List<TripOption>, selected: String?, onDismiss: () -> Unit, onSelect: (String) -> Unit) =
    JourneySheet(onDismiss, title = stringResource(R.string.trip_title)) {
        Column(Modifier.verticalScroll(rememberScrollState())) {
            trips.forEach { trip ->
                SettingRow(
                    trip.title,
                    Modifier.testTag("trip-${trip.id}"),
                    TimeText.range(trip.startDate, trip.endDate),
                    onClick = { onSelect(trip.id) },
                ) { if (trip.id == selected) JourneyIcon(JourneyIcons.Check, stringResource(R.string.calendar_target_mark), size = 20.dp) }
            }
        }
    }

private class License(val name: String, val license: String, val asset: String? = null)

/** 앱에 들어 있는 오픈소스. 글꼴과 아이콘은 라이선스 전문을 함께 넣는다. */
private val LICENSES = listOf(
    License("Inter", "SIL Open Font License 1.1", "licenses/OFL-Inter.txt"),
    License("Lucide", "ISC License", "licenses/ISC-Lucide.txt"),
    License("AndroidX, Jetpack Compose", "Apache License 2.0"),
    License("AppAuth for Android", "Apache License 2.0"),
    License("Coil", "Apache License 2.0"),
    License("Dagger, Hilt", "Apache License 2.0"),
    License("Firebase Android SDK", "Apache License 2.0"),
    License("Kotlin, kotlinx.coroutines, kotlinx.serialization", "Apache License 2.0"),
    License("Maps Compose", "Apache License 2.0"),
    License("OkHttp, Retrofit", "Apache License 2.0"),
    License("Tink", "Apache License 2.0"),
)

@Composable
internal fun LicenseSheet(onDismiss: () -> Unit) {
    val assets = LocalContext.current.assets
    var open by remember { mutableStateOf<License?>(null) }
    JourneySheet(onDismiss, title = open?.name ?: stringResource(R.string.about_licenses)) {
        Column(Modifier.heightIn(max = 560.dp).verticalScroll(rememberScrollState())) {
            val shown = open?.asset
            if (shown != null) {
                val text = remember(shown) { runCatching { assets.open(shown).bufferedReader().use { it.readText() } }.getOrDefault("") }
                Text(text, color = JourneyTheme.colors.textSub, style = JourneyType.sub)
            } else {
                LICENSES.forEach { item ->
                    SettingRow(item.name, subtitle = item.license, onClick = if (item.asset != null) ({ open = item }) else null) {
                        if (item.asset != null) JourneyIcon(JourneyIcons.ChevronRight, contentDescription = null, size = 20.dp)
                    }
                }
            }
        }
    }
}
