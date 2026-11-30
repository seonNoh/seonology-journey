package com.seonology.journey.ui.screens

import android.Manifest
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.google.android.gms.maps.model.CameraPosition
import com.google.android.gms.maps.model.LatLng
import com.google.maps.android.compose.ComposeMapColorScheme
import com.google.maps.android.compose.GoogleMap
import com.google.maps.android.compose.MapEffect
import com.google.maps.android.compose.MapUiSettings
import com.google.maps.android.compose.MapsComposeExperimentalApi
import com.google.maps.android.compose.Marker
import com.google.maps.android.compose.MarkerState
import com.google.maps.android.compose.rememberCameraPositionState
import com.seonology.journey.BuildConfig
import com.seonology.journey.api.model.HereContext
import com.seonology.journey.api.model.PartnerPresenceData
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.api.poly.CardDetails
import com.seonology.journey.data.local.MapThumbnailEntity
import com.seonology.journey.domain.NearbyLocal
import com.seonology.journey.domain.TimeText
import com.seonology.journey.location.LocationGuide
import com.seonology.journey.location.LocationPermissions
import com.seonology.journey.ui.MapDefaults
import com.seonology.journey.ui.components.Badge
import com.seonology.journey.ui.components.JourneySwitch
import com.seonology.journey.ui.components.ListRow
import com.seonology.journey.ui.components.ListTitle
import com.seonology.journey.ui.components.NoticeBar
import com.seonology.journey.ui.components.OutlineButton
import com.seonology.journey.ui.components.Tone
import com.seonology.journey.ui.theme.JourneyColors
import com.seonology.journey.ui.theme.JourneyDimens
import com.seonology.journey.ui.theme.LocalJourneyPalette
import com.seonology.journey.ui.theme.MonoBody
import java.io.File
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.OffsetDateTime

/**
 * 주변 지도(설계서 8.3 현장 가이드): 현재 동선 지도, 다음 교통편 출발 안내, 반경 내 후보 카드,
 * 현지어 주소 큰 글씨, 2인 위치 공유 토글.
 */
@Composable
fun NearbyScreen(
    trip: Trip?,
    cards: List<PlanCard>,
    days: List<TripDay>,
    here: HereContext?,
    partner: PartnerPresenceData?,
    sharing: Boolean,
    online: Boolean,
    thumbnails: List<MapThumbnailEntity>,
    onLocated: (Double, Double) -> Unit,
    onSharingChange: (Boolean) -> Unit,
    onSnapshot: (String, Bitmap) -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    var hasLocation by remember { mutableStateOf(LocationPermissions.hasFine(context)) }
    var bigCard by remember { mutableStateOf<PlanCard?>(null) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        hasLocation = LocationPermissions.hasFine(context)
    }
    var myLocation by remember { mutableStateOf<LatLng?>(null) }

    LaunchedEffect(hasLocation, trip?.id) {
        if (hasLocation && trip != null) {
            LocationGuide(context).lastLocation()?.let {
                myLocation = LatLng(it.latitude, it.longitude)
                onLocated(it.latitude, it.longitude)
            }
        }
    }

    if (trip == null) {
        EmptyState("받은 여정이 없습니다", modifier)
        return
    }

    Column(modifier.fillMaxSize().background(JourneyColors.White).verticalScroll(rememberScrollState())) {
        if (!hasLocation) {
            NoticeBar(
                "현재 위치를 쓰려면 위치 권한이 필요합니다",
                Tone.ACTIVE,
                "허용" to {
                    permission.launch(arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION))
                },
            )
        }
        here?.nextDeparture?.let { departure ->
            DepartureBanner(departure.card, departure.leaveAt)
        }
        MapArea(trip.id, cards, partner, myLocation, online, thumbnails, onSnapshot)

        ListTitle("위치 공유")
        ListRow(
            title = "2인 실시간 위치 공유",
            subtitle = if (trip.liveShareOn) "정확도 100m 이내 좌표만 보냅니다" else "이 여정은 위치 공유가 꺼져 있습니다",
            trailing = {
                JourneySwitch(
                    checked = sharing && trip.liveShareOn,
                    onChange = onSharingChange,
                    enabled = trip.liveShareOn && hasLocation,
                    label = "위치 공유",
                )
            },
        )
        partner?.let { p ->
            ListRow(
                title = p.username.value,
                subtitle = listOfNotNull(
                    if (p.online) "접속 중" else "접속 안 함",
                    // 상대 기기가 배터리 값을 보내지 않으면(null) 표시하지 않는다.
                    p.location?.batteryPct?.let { "배터리 $it%" },
                    TimeText.hourMinute(p.updatedAt, java.time.ZoneId.systemDefault().id)?.let { "$it 갱신" },
                ).joinToString(" · "),
                trailing = { Badge(if (p.online) "접속" else "오프라인", if (p.online) Tone.SUCCESS else Tone.NEUTRAL) },
            )
        }

        here?.reservationBriefing?.let { briefing ->
            ListTitle("현장 브리핑")
            ListRow(
                title = briefing.card.title,
                subtitle = listOfNotNull(briefing.card.placeNameLocal, briefing.card.address).joinToString("\n"),
                onClick = { bigCard = briefing.card },
                trailing = { briefing.card.bookingRef?.let { Text(it, style = MonoBody, color = JourneyColors.Text) } },
            )
        }

        ListTitle("근처 방문 예정")
        // 서버 응답이 없으면(오프라인) 기기에 저장된 카드와 현재 좌표로 같은 반경 기준을 적용한다.
        val nearby: List<Pair<PlanCard, Double>> = here?.nearbyCards?.map { it.card to it.distanceM }
            ?: myLocation?.let { NearbyLocal.within(cards, days, LocalDate.now(), it.latitude, it.longitude) }
            ?: emptyList()
        if (nearby.isEmpty()) {
            ListRow(title = if (myLocation == null) "현재 위치를 확인하지 못했습니다" else "반경 안의 후보가 없습니다", showDivider = false)
        }
        nearby.forEach { (card, distance) ->
            ListRow(
                title = card.title,
                subtitle = listOfNotNull(cardLine(card), card.notes).joinToString(" · ").ifEmpty { null },
                onClick = { bigCard = card },
                trailing = { Text("${distance.toInt()}m", style = MonoBody, color = JourneyColors.TextBody) },
            )
        }
        if (nearby.isNotEmpty()) {
            OutlineButton(
                "현지어 주소 크게 보기",
                onClick = { bigCard = nearby.first().first },
                modifier = Modifier.padding(JourneyDimens.Gutter),
            )
        }
    }
    bigCard?.let { BigAddressSheet(it) { bigCard = null } }
}

/** 다음 이동 출발 안내 띠. 카운트다운·노선·승강장. */
@Composable
private fun DepartureBanner(card: PlanCard, leaveAt: String) {
    val minutes = runCatching { Duration.between(Instant.now(), OffsetDateTime.parse(leaveAt).toInstant()).toMinutes() }.getOrNull()
    val transit = (card.details as? CardDetails.Transit)?.value
    NoticeBar(
        listOfNotNull(
            minutes?.let { if (it > 0) "${it}분 뒤 출발" else "지금 출발" },
            TimeText.hourMinute(leaveAt, card.timezone)?.let { "$it 출발" },
            card.title,
            transit?.depPlatform?.let { "승강장 $it" },
        ).joinToString(" · "),
        Tone.WARNING,
    )
}

@OptIn(MapsComposeExperimentalApi::class)
@Composable
private fun MapArea(
    tripId: String,
    cards: List<PlanCard>,
    partner: PartnerPresenceData?,
    me: LatLng?,
    online: Boolean,
    thumbnails: List<MapThumbnailEntity>,
    onSnapshot: (String, Bitmap) -> Unit,
) {
    val points = cards.mapNotNull { c -> c.geom?.let { c to LatLng(it.lat, it.lng) } }
    val snapshot = thumbnails.firstOrNull { it.key == tripId }?.path?.takeIf { File(it).exists() }
    Box(Modifier.fillMaxWidth().height(280.dp).background(JourneyColors.Gray05)) {
        when {
            BuildConfig.MAPS_ENABLED && online -> {
                val center = me ?: points.firstOrNull()?.second ?: MapDefaults.Center
                val camera = rememberCameraPositionState { position = CameraPosition.fromLatLngZoom(center, 13f) }
                var loaded by remember { mutableStateOf(false) }
                GoogleMap(
                    modifier = Modifier.fillMaxSize(),
                    cameraPositionState = camera,
                    uiSettings = MapUiSettings(zoomControlsEnabled = false, mapToolbarEnabled = false),
                    mapColorScheme = if (LocalJourneyPalette.current.isDark) ComposeMapColorScheme.DARK else ComposeMapColorScheme.LIGHT,
                    onMapLoaded = { loaded = true },
                ) {
                    points.forEach { (card, pos) -> Marker(state = MarkerState(pos), title = card.title) }
                    partner?.location?.let { Marker(state = MarkerState(LatLng(it.lat, it.lng)), title = partner.username.value) }
                    me?.let { Marker(state = MarkerState(it), title = "현재 위치") }
                    // 지도가 다 그려지면 정적 이미지를 저장해 오프라인에서 보여 준다.
                    MapEffect(loaded) { map ->
                        if (loaded) map.snapshot { bitmap -> bitmap?.let { onSnapshot(tripId, it) } }
                    }
                }
            }
            snapshot != null -> {
                val bitmap = remember(snapshot) { BitmapFactory.decodeFile(snapshot)?.asImageBitmap() }
                bitmap?.let { Image(it, contentDescription = "저장된 지도", contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize()) }
                Badge("오프라인 · 저장된 지도", Tone.NEUTRAL, Modifier.align(Alignment.TopStart).padding(JourneyDimens.Space8))
            }
            else -> {
                Text(
                    if (!BuildConfig.MAPS_ENABLED) "지도 키가 설정되지 않은 빌드입니다" else "오프라인이고 저장된 지도가 없습니다",
                    style = MaterialTheme.typography.bodyMedium,
                    color = JourneyColors.Caption,
                    modifier = Modifier.align(Alignment.Center),
                )
            }
        }
    }
    HorizontalDivider(thickness = JourneyDimens.Hairline, color = JourneyColors.Line)
}
