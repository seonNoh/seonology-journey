package com.seonology.journey.feature.settings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.seonology.journey.api.model.UserSettings
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.designsystem.SyncBadge
import com.seonology.journey.core.designsystem.SyncBadgeState
import com.seonology.journey.core.media.OriginalPolicy
import com.seonology.journey.core.media.UploadPreferences
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.core.notify.NotifyPreferences
import java.time.Instant
import java.time.LocalTime

@Composable
private fun SmallAction(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true) =
    JourneyButton(text, onClick, modifier, JourneyButtonStyle.Secondary, enabled = enabled)

/** 하나만 고르는 칩 묶음 */
@Composable
private fun <T> Choices(title: String, tag: String, options: List<T>, selected: T, label: @Composable (T) -> String, onSelect: (T) -> Unit) {
    Column(Modifier.fillMaxWidth().testTag(tag), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        SectionHeader(title)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            options.forEach { JourneyChip(label(it), selected = it == selected, onClick = { onSelect(it) }, modifier = Modifier.testTag("$tag-$it")) }
        }
    }
}

@Composable
internal fun LanguageSection(onSelect: (AppLanguage) -> Unit) {
    val current = AppLanguage.of(LocalConfiguration.current.locales[0])
    Choices(stringResource(R.string.language_title), "language", AppLanguage.entries, current, { it.label }, onSelect)
}

@Composable
internal fun ThemeSection(theme: ThemeMode, onSelect: (ThemeMode) -> Unit) =
    Choices(stringResource(R.string.theme_title), "theme", ThemeMode.entries, theme, { stringResource(it.label) }, onSelect)

@Composable
internal fun AmountsSection(hidden: Boolean, onChange: (Boolean) -> Unit) = Section(stringResource(R.string.amounts_title), "amounts") {
    SwitchRow(stringResource(R.string.amounts_title), hidden, onChange, Modifier.testTag("hide-amounts"), stringResource(R.string.amounts_hint))
}

@Composable
internal fun LedgerLockSection(on: Boolean, onChange: (Boolean) -> Unit) = Section(stringResource(R.string.lock_title), "ledger-lock-section") {
    SwitchRow(stringResource(R.string.lock_title), on, onChange, Modifier.testTag("ledger-lock"), stringResource(R.string.lock_hint))
}

private enum class QuietEdge { From, To }

@Composable
internal fun NotifySection(notify: NotifySettings?, push: PushState, actions: SettingsActions) {
    var editing by rememberSaveable { mutableStateOf<QuietEdge?>(null) }
    val enabled = notify != null
    val shown = notify ?: NotifySettings()
    Section(
        stringResource(R.string.notify_title), "notify",
        hint = stringResource(if (enabled) R.string.notify_hint else R.string.notify_waiting),
    ) {
        for ((kind, label) in listOf(NotifyPreferences.DEPARTURE to R.string.notify_departure, NotifyPreferences.NEARBY to R.string.notify_nearby)) {
            SwitchRow(stringResource(label), shown.on(kind), { actions.setNotify(kind, it) }, Modifier.testTag("notify-$kind"), enabled = enabled)
            RowDivider()
        }
        SwitchRow(
            stringResource(R.string.notify_quiet), shown.quiet,
            { on -> if (on) actions.setQuiet(QUIET_FROM, QUIET_TO) else actions.setQuiet(null, null) },
            Modifier.testTag("quiet"), stringResource(R.string.notify_quiet_hint), enabled,
        )
        if (shown.quiet) {
            SettingRow(stringResource(R.string.notify_quiet_from), Modifier.testTag("quiet-from"), onClick = { editing = QuietEdge.From }) {
                StatusPill(shown.quietFrom.orEmpty())
            }
            SettingRow(stringResource(R.string.notify_quiet_to), Modifier.testTag("quiet-to"), onClick = { editing = QuietEdge.To }) {
                StatusPill(shown.quietTo.orEmpty())
            }
        }
        RowDivider()
        SettingRow(
            stringResource(R.string.push_title),
            subtitle = stringResource(
                when (push) {
                    PushState.Registered -> R.string.push_registered
                    PushState.Waiting -> R.string.push_waiting
                    PushState.Unsupported -> R.string.push_unsupported
                },
            ),
        )
        RowDivider()
        SettingRow(stringResource(R.string.alarm_title), subtitle = stringResource(R.string.alarm_defaults))
    }

    val from = parseTime(shown.quietFrom)
    val to = parseTime(shown.quietTo)
    val edge = editing
    if (edge != null && from != null && to != null) {
        val first = edge == QuietEdge.From
        TimeDialog(
            title = stringResource(if (first) R.string.notify_quiet_from else R.string.notify_quiet_to),
            initial = if (first) from else to,
            other = if (first) to else from,
            onDismiss = { editing = null },
            onConfirm = {
                editing = null
                if (first) actions.setQuiet(it, to) else actions.setQuiet(from, it)
            },
        )
    }
}

/** 웹과 같은 처음 값 */
private val QUIET_FROM: LocalTime = LocalTime.of(22, 0)
private val QUIET_TO: LocalTime = LocalTime.of(7, 0)

private fun parseTime(value: String?): LocalTime? = value?.let { runCatching { LocalTime.parse(it) }.getOrNull() }

/** 이 휴대폰의 올리기 설정. 모든 사진을 읽을 수 없으면([photos]가 false) 자동 올리기는 켜지지 않고, 켠 뒤에 권한을 거두면 멈춘다. */
@Composable
internal fun UploadSection(uploads: UploadPreferences, photos: Boolean, actions: SettingsActions, onAuto: (Boolean) -> Unit) =
    Section(stringResource(R.string.uploads_title), "uploads", hint = stringResource(R.string.uploads_hint)) {
        val auto = when {
            photos -> R.string.uploads_auto_hint
            uploads.auto -> R.string.uploads_auto_stopped
            else -> R.string.uploads_auto_needs
        }
        SwitchRow(stringResource(R.string.uploads_auto), uploads.auto, onAuto, Modifier.testTag("uploads-auto"), stringResource(auto))
        RowDivider()
        SwitchRow(
            stringResource(R.string.uploads_wifi), uploads.photosWifiOnly, actions::setPhotosWifiOnly,
            Modifier.testTag("uploads-wifi"), stringResource(R.string.uploads_wifi_hint),
        )
        RowDivider()
        ChoiceRow(
            stringResource(R.string.uploads_originals), stringResource(uploads.originals.hint), "originals",
            OriginalPolicy.entries, uploads.originals, { stringResource(it.label) }, actions::setOriginals,
        )
    }

/** 이동 경로의 기록 방식. 앱을 열지 않아도 이어서 기록하려면 항상 허용 위치가 필요하다. */
@Composable
internal fun TrackSection(
    track: TrackState,
    trips: List<TripOption>,
    permissions: Map<PermissionKind, PermissionState>,
    onAllowAlways: () -> Unit,
    onSelect: (UserSettings.TrackMode) -> Unit,
) = Section(stringResource(R.string.track_title), "track", hint = stringResource(R.string.track_hint)) {
    val mode = track.mode
    ChoiceRow(
        stringResource(R.string.track_mode), stringResource(mode?.hint ?: R.string.notify_waiting), "track-mode",
        UserSettings.TrackMode.entries, mode, { stringResource(it.label) }, onSelect, enabled = mode != null,
    )
    if (mode == null || mode == UserSettings.TrackMode.OFF) return@Section
    if (track.recordingTrip != null) {
        RowDivider()
        SettingRow(stringResource(R.string.track_recording), Modifier.testTag("track-recording"), trips.find { it.id == track.recordingTrip }?.title) {
            StatusPill(stringResource(R.string.track_recording_mark), tone = StatusTone.Brand, icon = JourneyIcons.Locate)
        }
    }
    when {
        permissions[PermissionKind.LOCATION] != PermissionState.Granted -> {
            RowDivider()
            SettingRow(stringResource(R.string.track_denied), Modifier.testTag("track-location")) {
                SmallAction(stringResource(R.string.permission_allow), { onSelect(mode) }, Modifier.testTag("track-allow-location"))
            }
        }

        permissions[PermissionKind.BACKGROUND_LOCATION] != PermissionState.Granted -> {
            RowDivider()
            SettingRow(stringResource(R.string.permission_background), Modifier.testTag("track-background"), stringResource(R.string.track_background_hint)) {
                SmallAction(stringResource(R.string.permission_allow), onAllowAlways, Modifier.testTag("track-allow-background"))
            }
        }
    }
}

private class PermissionText(val title: Int, val hint: Int, val partial: Int, val icon: Int)

private fun text(kind: PermissionKind) = when (kind) {
    PermissionKind.NOTIFICATIONS ->
        PermissionText(R.string.permission_notifications, R.string.permission_notifications_hint, R.string.permission_notifications_hint, JourneyIcons.Bell)
    PermissionKind.CAMERA -> PermissionText(R.string.permission_camera, R.string.permission_camera_hint, R.string.permission_camera_hint, JourneyIcons.Camera)
    PermissionKind.PHOTOS -> PermissionText(R.string.permission_photos, R.string.permission_photos_hint, R.string.permission_photos_partial, JourneyIcons.Photos)
    PermissionKind.LOCATION ->
        PermissionText(R.string.permission_location, R.string.permission_location_hint, R.string.permission_location_partial, JourneyIcons.Locate)
    PermissionKind.BACKGROUND_LOCATION ->
        PermissionText(R.string.permission_background, R.string.permission_background_hint, R.string.permission_background_hint, JourneyIcons.Places)
}

@Composable
internal fun PermissionSection(permissions: Map<PermissionKind, PermissionState>, onRequest: (PermissionKind) -> Unit) =
    Section(stringResource(R.string.permission_title), "permissions") {
        PermissionKind.entries.forEachIndexed { index, kind ->
            if (index > 0) RowDivider()
            val state = permissions[kind] ?: PermissionState.Denied
            val words = text(kind)
            val hint = stringResource(if (state == PermissionState.Partial) words.partial else words.hint)
            SettingRow(
                stringResource(words.title),
                Modifier.testTag("permission-$kind"),
                if (state == PermissionState.NeedsLocation) "$hint ${stringResource(R.string.permission_background_first)}" else hint,
                words.icon,
            ) {
                when (state) {
                    PermissionState.Granted -> StatusPill(stringResource(R.string.permission_granted), tone = StatusTone.Success, icon = JourneyIcons.Check)
                    PermissionState.NeedsLocation -> Unit
                    PermissionState.Partial, PermissionState.Denied -> {
                        val name = stringResource(words.title)
                        val action = stringResource(R.string.permission_allow)
                        SmallAction(action, { onRequest(kind) }, Modifier.testTag("allow-$kind").semantics { contentDescription = "$name $action" })
                    }
                }
            }
        }
    }

/** 장소의 설정. `:app`이 장소 기능이 있을 때만 여는 함수를 넘긴다. */
@Composable
internal fun PlacesSection(onZones: (() -> Unit)?, onHistory: (() -> Unit)?) {
    if (onZones == null && onHistory == null) return
    Section(stringResource(R.string.settings_places), "places") {
        if (onZones != null) {
            SettingRow(
                stringResource(R.string.settings_zones), Modifier.testTag("open-zones"), stringResource(R.string.settings_zones_hint), JourneyIcons.EyeOff, onZones,
            )
        }
        if (onZones != null && onHistory != null) RowDivider()
        if (onHistory != null) {
            SettingRow(
                stringResource(R.string.settings_history), Modifier.testTag("open-history"), stringResource(R.string.settings_history_hint), JourneyIcons.Image, onHistory,
            )
        }
    }
}

@Composable
internal fun TripSection(trip: TripOption?, onChoose: () -> Unit) =
    Section(stringResource(R.string.trip_title), "trip", hint = stringResource(R.string.trip_hint)) {
        if (trip == null) {
            SettingRow(stringResource(R.string.trip_none))
        } else {
            SettingRow(trip.title, subtitle = TimeText.range(trip.startDate, trip.endDate), icon = JourneyIcons.Trips) {
                SmallAction(stringResource(R.string.trip_change), onChoose, Modifier.testTag("trip-change"))
            }
        }
    }

@Composable
private fun LoadFailed(onRetry: () -> Unit) = SettingRow(stringResource(R.string.settings_load_failed)) {
    SmallAction(stringResource(R.string.settings_retry), onRetry)
}

@Composable
internal fun CalendarSection(state: CalendarState, hasTrip: Boolean, actions: SettingsActions, onConnect: () -> Unit) =
    Section(stringResource(R.string.calendar_title), "calendar") {
        when (state) {
            CalendarState.Loading -> SettingRow(stringResource(R.string.settings_loading))
            CalendarState.Unavailable -> LoadFailed(actions::reload)
            CalendarState.NotConnected ->
                SettingRow(stringResource(R.string.calendar_not_connected), subtitle = stringResource(R.string.calendar_not_connected_hint), icon = JourneyIcons.Calendar) {
                    SmallAction(stringResource(R.string.calendar_connect), onConnect, Modifier.testTag("calendar-connect"))
                }

            is CalendarState.Connected -> Connected(state, hasTrip, actions)
        }
    }

@Composable
private fun Connected(state: CalendarState.Connected, hasTrip: Boolean, actions: SettingsActions) {
    val target = state.calendars?.find { it.id == state.targetId }?.summary ?: state.targetId
    SettingRow(state.email, subtitle = "${stringResource(R.string.calendar_target)} · $target", icon = JourneyIcons.Calendar)
    RowDivider()
    SwitchRow(
        stringResource(R.string.calendar_sync), state.syncOn, actions::setCalendarSync,
        Modifier.testTag("calendar-sync"), stringResource(R.string.calendar_sync_hint),
    )
    if (state.calendars == null) {
        RowDivider()
        LoadFailed(actions::reload)
    }
    state.calendars.orEmpty().forEach { calendar ->
        RowDivider()
        val notes = listOfNotNull(
            stringResource(R.string.calendar_primary).takeIf { calendar.primary },
            calendar.timezone,
            stringResource(R.string.calendar_read_only).takeIf { !calendar.writable },
        ).joinToString(" · ")
        SettingRow(calendar.summary, Modifier.testTag("calendar-${calendar.id}"), notes.ifEmpty { null }) {
            when {
                calendar.id == state.targetId ->
                    StatusPill(stringResource(R.string.calendar_target_mark), tone = StatusTone.Brand, icon = JourneyIcons.Check)
                calendar.writable -> {
                    val action = stringResource(R.string.calendar_choose)
                    SmallAction(action, { actions.setTargetCalendar(calendar.id) }, Modifier.semantics { contentDescription = "${calendar.summary} $action" })
                }
            }
        }
    }
    if (hasTrip) {
        RowDivider()
        SettingRow(stringResource(R.string.calendar_sync_trip)) {
            SmallAction(stringResource(R.string.calendar_sync_run), actions::syncCalendar, Modifier.testTag("calendar-sync-trip"))
        }
    }
}

@Composable
internal fun JobsSection(state: JobsState, actions: SettingsActions) = Section(stringResource(R.string.jobs_title), "jobs") {
    val locale = LocalConfiguration.current.locales[0]
    when (state) {
        JobsState.Loading -> SettingRow(stringResource(R.string.settings_loading))
        JobsState.Unavailable -> LoadFailed(actions::reload)
        is JobsState.Loaded -> {
            if (state.jobs.isEmpty()) SettingRow(stringResource(R.string.jobs_empty))
            state.jobs.forEachIndexed { index, job ->
                if (index > 0) RowDivider()
                val name = stringResource(jobLabel(job.jobType))
                val action = stringResource(R.string.settings_retry)
                val detail = listOfNotNull(
                    stringResource(job.reason.label), stringResource(R.string.jobs_attempts, job.attempts), dateTime(job.updatedAt, locale),
                ).joinToString(" · ")
                SettingRow(name, Modifier.testTag("job-${job.id}"), detail) {
                    SmallAction(action, { actions.retryJob(job.id) }, Modifier.semantics { contentDescription = "$name $action" })
                }
            }
        }
    }
}

@Composable
internal fun TrashSection(trips: List<DeletedTrip>, onRestore: (String) -> Unit) =
    Section(stringResource(R.string.trash_title), "trash", hint = stringResource(R.string.trash_hint)) {
        val locale = LocalConfiguration.current.locales[0]
        if (trips.isEmpty()) SettingRow(stringResource(R.string.trash_empty))
        trips.forEachIndexed { index, trip ->
            if (index > 0) RowDivider()
            val named = stringResource(R.string.trash_restore_named, trip.title)
            val deleted = stringResource(R.string.trash_deleted_at, date(Instant.ofEpochMilli(trip.deletedAt), locale))
            SettingRow(trip.title, Modifier.testTag("trash-${trip.id}"), "${TimeText.range(trip.startDate, trip.endDate)} · $deleted", JourneyIcons.Trash) {
                SmallAction(stringResource(R.string.trash_restore), { onRestore(trip.id) }, Modifier.semantics { contentDescription = named })
            }
        }
    }

@Composable
internal fun SyncSection(lastAt: Long?, syncing: Boolean, waiting: Int, onSync: () -> Unit) = Section(stringResource(R.string.sync_title), "sync") {
    val locale = LocalConfiguration.current.locales[0]
    SettingRow(
        stringResource(R.string.sync_last),
        subtitle = lastAt?.let { dateTime(Instant.ofEpochMilli(it), locale) } ?: stringResource(R.string.sync_never),
        icon = JourneyIcons.Refresh,
    ) {
        SmallAction(stringResource(if (syncing) R.string.sync_running else R.string.sync_now), onSync, Modifier.testTag("sync-now"), enabled = !syncing)
    }
    if (waiting > 0) SyncBadge(SyncBadgeState.Pending, Modifier.padding(start = JourneySpace.page, bottom = 12.dp), waiting)
}

@Composable
internal fun AboutSection(version: String, onLicenses: () -> Unit) = Section(stringResource(R.string.about_title), "about") {
    SettingRow(stringResource(R.string.about_version)) { StatusPill(version) }
    RowDivider()
    SettingRow(stringResource(R.string.about_licenses), Modifier.testTag("licenses"), onClick = onLicenses) {
        JourneyIcon(JourneyIcons.ChevronRight, contentDescription = null, size = 20.dp, tint = JourneyTheme.colors.iconSoft)
    }
}

@Composable
internal fun AccountSection(account: Account?, onSignOut: () -> Unit) = Section(stringResource(R.string.account_title), "account") {
    SettingRow(account?.name ?: stringResource(R.string.account_unknown), subtitle = account?.username, icon = JourneyIcons.User) {
        JourneyButton(stringResource(R.string.signout), onSignOut, Modifier.testTag("sign-out"), JourneyButtonStyle.Danger)
    }
}
