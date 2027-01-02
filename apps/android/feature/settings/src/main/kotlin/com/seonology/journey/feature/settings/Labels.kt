package com.seonology.journey.feature.settings

import android.text.format.DateFormat
import androidx.annotation.StringRes
import com.seonology.journey.api.model.CalendarListEntry
import com.seonology.journey.api.model.FailedJob
import com.seonology.journey.api.model.UserSettings
import com.seonology.journey.core.media.OriginalPolicy
import java.time.Instant
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

@get:StringRes
internal val ThemeMode.label: Int get() = when (this) {
    ThemeMode.SYSTEM -> R.string.theme_system
    ThemeMode.LIGHT -> R.string.theme_light
    ThemeMode.DARK -> R.string.theme_dark
}

@get:StringRes
internal val OriginalPolicy.label: Int get() = when (this) {
    OriginalPolicy.ALL -> R.string.originals_all
    OriginalPolicy.FAVORITES -> R.string.originals_favorites
    OriginalPolicy.PLAYBACK -> R.string.originals_playback
}

@get:StringRes
internal val OriginalPolicy.hint: Int get() = when (this) {
    OriginalPolicy.ALL -> R.string.originals_all_hint
    OriginalPolicy.FAVORITES -> R.string.originals_favorites_hint
    OriginalPolicy.PLAYBACK -> R.string.originals_playback_hint
}

@get:StringRes
internal val UserSettings.TrackMode.label: Int get() = when (this) {
    UserSettings.TrackMode.OFF -> R.string.track_off
    UserSettings.TrackMode.BALANCED -> R.string.track_balanced
    UserSettings.TrackMode.PRECISE -> R.string.track_precise
}

@get:StringRes
internal val UserSettings.TrackMode.hint: Int get() = when (this) {
    UserSettings.TrackMode.OFF -> R.string.track_off_hint
    UserSettings.TrackMode.BALANCED -> R.string.track_balanced_hint
    UserSettings.TrackMode.PRECISE -> R.string.track_precise_hint
}

/** 서버의 작업 이름(`job_type`) */
@StringRes
internal fun jobLabel(type: String): Int = when (type) {
    "media.extract_exif" -> R.string.job_media_exif
    "media.analyze" -> R.string.job_media_analyze
    "media.curate_album", "media.curate_result" -> R.string.job_media_curate
    "media.delete_objects" -> R.string.job_media_delete
    "calendar.sync_card" -> R.string.job_calendar_card
    "calendar.move_event" -> R.string.job_calendar_move
    "calendar.finish_transition" -> R.string.job_calendar_switch
    "push.context_alert" -> R.string.job_push
    else -> R.string.job_other
}

@get:StringRes
internal val FailedJob.Reason.label: Int get() = when (this) {
    FailedJob.Reason.PROVIDER_UNAVAILABLE -> R.string.job_reason_provider
    FailedJob.Reason.RATE_LIMITED -> R.string.job_reason_rate
    FailedJob.Reason.DEADLINE_EXCEEDED -> R.string.job_reason_deadline
    FailedJob.Reason.VALIDATION_FAILED -> R.string.job_reason_validation
    FailedJob.Reason.WORKER_LEASE_EXPIRED -> R.string.job_reason_lease
    FailedJob.Reason.JOB_FAILED -> R.string.job_reason_failed
}

/** 서버는 쓰기 권한이 없는 캘린더를 대상으로 받지 않는다. 권한을 알려 주지 않은 캘린더는 고를 수 있게 둔다. */
internal val CalendarListEntry.writable: Boolean get() = accessRole == null || accessRole in setOf("owner", "writer")

/** `12월 31일 21:05`, `12月31日 21:05` */
internal fun dateTime(at: Instant, locale: Locale): String = format(at, "MMMdHm", locale)

/** `12월 31일`, `12月31日` */
internal fun date(at: Instant, locale: Locale): String = format(at, "MMMd", locale)

internal fun dateTime(iso: String, locale: Locale): String? = runCatching { dateTime(OffsetDateTime.parse(iso).toInstant(), locale) }.getOrNull()

private fun format(at: Instant, skeleton: String, locale: Locale) =
    DateTimeFormatter.ofPattern(DateFormat.getBestDateTimePattern(locale, skeleton), locale).withZone(ZoneId.systemDefault()).format(at)
