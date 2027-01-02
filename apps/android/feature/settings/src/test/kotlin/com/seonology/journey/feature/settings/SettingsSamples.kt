package com.seonology.journey.feature.settings

import com.seonology.journey.api.model.CalendarListEntry
import com.seonology.journey.api.model.FailedJob
import com.seonology.journey.api.model.UserSettings
import com.seonology.journey.core.media.UploadPreferences
import com.seonology.journey.core.testing.DeviceCase

/** 화면 시험에 쓰는 자료. 이름, 주소, 여행은 모두 지어낸 값이다. */
internal fun sampleState(device: DeviceCase = DeviceCase()): SettingsState {
    fun say(korean: String, japanese: String) = if (device.japanese) japanese else korean
    return SettingsState(
        account = Account(say("김여정", "山田花子"), "traveler"),
        theme = if (device.dark) ThemeMode.DARK else ThemeMode.LIGHT,
        hideAmounts = true,
        ledgerLock = true,
        notify = NotifySettings(mapOf("nearby" to false), "22:00", "07:00"),
        push = PushState.Registered,
        uploads = UploadPreferences(),
        track = TrackState(UserSettings.TrackMode.BALANCED, "trip-1"),
        trips = listOf(
            TripOption("trip-1", say("겨울 온천 여행", "冬の温泉旅行"), "2027-01-10", "2027-01-12"),
            TripOption("trip-2", say("봄 여행", "春の旅行"), "2027-04-02", "2027-04-05"),
        ),
        tripId = "trip-1",
        calendar = CalendarState.Connected(
            "traveler@example.com", "main", true,
            listOf(
                CalendarListEntry("main", say("여행", "旅行"), true, "Asia/Tokyo", "owner"),
                CalendarListEntry("team", say("가족", "家族"), false, "Asia/Seoul", "writer"),
                CalendarListEntry("holiday", say("공휴일", "祝日"), false, null, "reader"),
            ),
        ),
        jobs = JobsState.Loaded(
            listOf(
                FailedJob("job-1", "calendar.sync_card", FailedJob.Reason.PROVIDER_UNAVAILABLE, 6, "2026-12-30T03:05:00Z"),
                FailedJob("job-2", "media.analyze", FailedJob.Reason.RATE_LIMITED, 3, "2026-12-30T04:10:00Z"),
            ),
        ),
        trash = listOf(DeletedTrip("trip-9", say("취소한 여행", "中止した旅行"), "2026-11-01", "2026-11-03", 1_798_600_000_000, "{}")),
        lastSyncAt = 1_798_600_000_000,
        waiting = 2,
        version = "1.17.0",
    )
}

internal val samplePermissions = mapOf(
    PermissionKind.NOTIFICATIONS to PermissionState.Granted,
    PermissionKind.CAMERA to PermissionState.Denied,
    PermissionKind.PHOTOS to PermissionState.Partial,
    PermissionKind.LOCATION to PermissionState.Partial,
    PermissionKind.BACKGROUND_LOCATION to PermissionState.NeedsLocation,
)
