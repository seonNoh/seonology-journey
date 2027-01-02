package com.seonology.journey.feature.trips

import android.Manifest
import android.content.Intent
import android.graphics.Bitmap
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.HereContext
import com.seonology.journey.api.model.PartnerPresenceData
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.poly.CardDetails
import com.seonology.journey.core.database.PlanCardDao
import com.seonology.journey.core.database.PlanCardRow
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripDayDao
import com.seonology.journey.core.database.TripDayRow
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.FoldPosture
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyFold
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.designsystem.TabletopPanes
import com.seonology.journey.core.designsystem.rememberFold
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.CardStatus
import com.seonology.journey.core.model.NearbyLocal
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.core.model.TripStatus
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.sync.Edits
import com.seonology.journey.core.sync.RealtimeTripClient
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import java.io.File
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/** 다음 이동. [leaveAt]은 나서야 하는 시각이고 서버의 안내가 없으면 출발 시각이다. */
data class Departure(val card: PlanCard, val leaveAt: String)

object NearbyPlan {
    /** 떠난 직후에도 승강장을 볼 수 있게 5분 동안 남겨 둔다. */
    private val AFTER: Duration = Duration.ofMinutes(5)
    private val AHEAD: Duration = Duration.ofHours(24)

    /** 서버의 안내가 없을 때 저장된 교통 카드에서 24시간 안의 다음 출발을 찾는다. */
    fun next(cards: List<PlanCard>, now: Instant): Departure? = cards
        .filter { it.category == CardCategory.TRANSIT && it.status != CardStatus.COMPLETED && it.status != CardStatus.SKIPPED }
        .mapNotNull { card -> card.startAt?.let { iso -> instantMs(iso)?.let { Triple(card, iso, it) } } }
        .filter { (_, _, at) -> at in now.minus(AFTER).toEpochMilli()..now.plus(AHEAD).toEpochMilli() }
        .minByOrNull { it.third }
        ?.let { (card, iso, _) -> Departure(card, iso) }

    /** 남은 분. 1분이 안 남았거나 지났으면 0 이하 */
    fun minutesLeft(leaveAt: String, now: Instant): Long? = instantMs(leaveAt)?.let { Math.floorDiv(it - now.toEpochMilli(), 60_000L) }
}

data class NearbyState(
    val trip: Trip?,
    val cards: List<PlanCard> = emptyList(),
    val departure: Departure? = null,
    val briefing: PlanCard? = null,
    val nearby: List<Pair<PlanCard, Double>> = emptyList(),
    val location: Pair<Double, Double>? = null,
    /** 현재 위치를 볼 수 있음 */
    val allowed: Boolean = false,
    /** 상대에게 보낼 만큼 정확한 위치를 볼 수 있음 */
    val precise: Boolean = false,
    val partner: PartnerPresenceData? = null,
    val online: Boolean = true,
    val now: Instant = Instant.now(),
)

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = NearbyViewModel.Factory::class)
class NearbyViewModel @AssistedInject constructor(
    @Assisted openedId: String,
    trips: TripDao,
    days: TripDayDao,
    cards: PlanCardDao,
    api: JourneyApi,
    undo: UndoQueue,
    selection: TripSelection,
    private val locator: Locator,
    private val realtime: RealtimeTripClient,
    private val snapshots: MapSnapshots,
    private val engine: SyncEngine,
    private val trigger: SyncTrigger,
    connection: Connection,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(tripId: String): NearbyViewModel
    }

    private class Local(val trip: Trip?, val rows: List<PlanCardRow>, val days: List<TripDayRow>)
    private data class Position(val at: Pair<Double, Double>? = null, val allowed: Boolean = false, val precise: Boolean = false)

    private val tripId = engine.current(openedId)
    private val trip = tripId.flatMapLatest { trips.observe(it) }.map { row -> row?.let { decode<Trip>(it.payload) } }
    private val position = MutableStateFlow(Position(allowed = locator.allowed(), precise = locator.precise()))
    private val loader = HereLoader(viewModelScope) { id, lat, lng -> api.here(id, lat, lng) }

    /** 남은 시간을 분마다 다시 센다. */
    private val clock = flow {
        while (true) {
            val now = Instant.now()
            emit(now)
            delay(60_000 - now.toEpochMilli() % 60_000)
        }
    }

    private val local = combine(trip, tripId.flatMapLatest { cards.observe(it) }, tripId.flatMapLatest { days.observe(it) }, undo.hidden) { trip, rows, days, hidden ->
        Local(trip, rows.filter { it.id !in hidden }, days)
    }

    val state: StateFlow<NearbyState?> = combine(
        local, loader.here, position, combine(realtime.partner, connection.online) { partner, online -> partner to online }, clock,
    ) { local, here, position, (partner, online), now -> build(local, here, position, partner, online, now) }
        .flowOn(Dispatchers.Default)
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    private fun build(local: Local, here: HereContext?, position: Position, partner: PartnerPresenceData?, online: Boolean, now: Instant): NearbyState {
        val all = local.rows.mapNotNull { decode<PlanCard>(it.payload) }
        val byId = all.associateBy { it.id }
        // 서버의 응답이 없으면 저장된 일정과 현재 위치로 같은 반경 기준을 적용한다.
        val nearby = here?.nearbyCards?.map { it.card to it.distanceM } ?: position.at?.let { (lat, lng) ->
            val today = runCatching { now.atZone(ZoneId.of(local.trip?.timezone ?: "")) }.getOrElse { now.atZone(ZoneId.systemDefault()) }.toLocalDate()
            NearbyLocal.within(local.rows, local.days, today, lat, lng).mapNotNull { (row, distance) -> byId[row.id]?.let { it to distance } }
        }
        return NearbyState(
            trip = local.trip,
            cards = all,
            departure = here?.nextDeparture?.let { Departure(it.card, it.leaveAt) } ?: NearbyPlan.next(all, now),
            briefing = here?.reservationBriefing?.card,
            nearby = nearby.orEmpty(),
            location = position.at,
            allowed = position.allowed,
            precise = position.precise,
            partner = partner,
            online = online,
            now = now,
        )
    }

    init {
        selection.select(openedId)
        // 서버는 진행 중인 여행만 안내한다. 그 밖의 여행과 인터넷이 없을 때는 저장된 일정으로 계산한다.
        viewModelScope.launch {
            combine(trip, connection.online) { trip, online -> trip?.takeIf { online && it.onServer && it.status == TripStatus.ONGOING }?.id }
                .distinctUntilChanged()
                .collect { loader.onTrip(it) }
        }
    }

    /** 현재 위치를 다시 확인하고 안내를 새로 받는다. 권한을 바꾸고 돌아왔을 때도 부른다. */
    fun locate() = viewModelScope.launch {
        position.value = position.value.copy(allowed = locator.allowed(), precise = locator.precise())
        val found = locator.current() ?: return@launch
        position.value = position.value.copy(at = found.latitude to found.longitude)
        loader.onLocated(found.latitude, found.longitude)
    }

    fun watchPartner(tripId: String) = realtime.acquire(HOLDER, tripId)
    fun leavePartner() = realtime.release(HOLDER)

    /** 여행의 공유가 꺼져 있으면 켜서 저장한 뒤에 [then]을 부른다. */
    fun allowSharing(trip: Trip, then: () -> Unit) = viewModelScope.launch {
        if (!trip.liveShareOn) {
            engine.save(Edits.updateTrip(trip.id, JsonObject(mapOf("live_share_on" to JsonPrimitive(true)))))
            trigger.request()
        }
        then()
    }

    fun snapshot(tripId: String): File? = snapshots.find(tripId)
    fun saveSnapshot(bitmap: Bitmap) = viewModelScope.launch { snapshots.save(tripId.first(), bitmap) }

    private companion object {
        const val HOLDER = "nearby"
    }
}

@Composable
fun NearbyRoute(
    tripId: String,
    mapsEnabled: Boolean,
    sharing: Boolean,
    onBack: () -> Unit,
    onTab: (tripId: String, tab: TripTab) -> Unit,
    onSharingChange: (tripId: String, on: Boolean) -> Unit,
    onTripSelected: (tripId: String) -> Unit,
    viewModel: NearbyViewModel = hiltViewModel<NearbyViewModel, NearbyViewModel.Factory>(creationCallback = { it.create(tripId) }),
) {
    val loaded by viewModel.state.collectAsStateWithLifecycle()
    val context = LocalContext.current
    var denied by rememberSaveable { mutableStateOf(false) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { result ->
        denied = result.values.none { it }
        viewModel.locate()
    }
    LifecycleResumeEffect(viewModel) {
        viewModel.locate()
        onPauseOrDispose {}
    }
    val trip = loaded?.trip
    LaunchedEffect(trip?.id) { trip?.id?.let(onTripSelected) }
    val watched = trip?.takeIf { it.onServer }?.id
    LifecycleStartEffect(watched) {
        if (watched != null) viewModel.watchPartner(watched)
        onStopOrDispose { if (watched != null) viewModel.leavePartner() }
    }
    val state = loaded ?: return
    NearbyScreen(
        state = state,
        sharing = sharing,
        mapsEnabled = mapsEnabled,
        permissionDenied = denied,
        fold = rememberFold(),
        snapshot = remember(trip?.id, state.online) { trip?.let { viewModel.snapshot(it.id) } },
        onBack = onBack,
        onTab = { onTab(trip?.id ?: tripId, it) },
        onAllow = {
            if (denied) {
                // 두 번 거부하면 시스템이 더 묻지 않으므로 설정 화면을 연다.
                context.start(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, "package:${context.packageName}".toUri()))
            } else {
                permission.launch(arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION))
            }
        },
        onLocate = { viewModel.locate() },
        onSharingChange = { on ->
            if (trip != null) if (on) viewModel.allowSharing(trip) { onSharingChange(trip.id, true) } else onSharingChange(trip.id, false)
        },
        onSnapshot = { viewModel.saveSnapshot(it) },
    )
}

/** 현장 안내. 접은 화면은 지도를 위에, 펼친 화면은 오른쪽에 둔다. 반쯤 접어 세우면 위에는 지도만, 아래에는 나머지를 둔다. */
@Composable
fun NearbyScreen(
    state: NearbyState,
    modifier: Modifier = Modifier,
    sharing: Boolean = false,
    mapsEnabled: Boolean = false,
    permissionDenied: Boolean = false,
    fold: JourneyFold = JourneyFold(),
    snapshot: File? = null,
    onBack: () -> Unit = {},
    onTab: (TripTab) -> Unit = {},
    onAllow: () -> Unit = {},
    onLocate: () -> Unit = {},
    onSharingChange: (Boolean) -> Unit = {},
    onSnapshot: (Bitmap) -> Unit = {},
) {
    val snackbar = remember { SnackbarHostState() }
    val trip = state.trip
    if (trip == null) {
        ScreenFrame("", snackbar, modifier, onBack = onBack) {
            EmptyState(stringResource(R.string.trip_missing), description = stringResource(R.string.trip_missing_message), icon = JourneyIcons.Trips)
        }
        return
    }
    var addressOf by rememberSaveable { mutableStateOf<String?>(null) }
    var picked by rememberSaveable { mutableStateOf<String?>(null) }
    val map: @Composable (Modifier) -> Unit = { mapModifier ->
        TripMap(
            state.cards.mapNotNull { card -> card.geom?.let { MapPin(card.id, card.title, it.lat, it.lng) } },
            mapsEnabled, state.online, snapshot, mapModifier.testTag("trip-map"), picked, state.location,
            partner = state.partner?.let { partner -> partner.location?.let { MapPin("partner", partner.username.value, it.lat, it.lng) } },
            onSelect = { picked = it }, onSnapshot = onSnapshot,
        )
    }
    val guide: @Composable () -> Unit = {
        Column(Modifier.padding(JourneySpace.page), verticalArrangement = Arrangement.spacedBy(16.dp)) {
            Guide(state, trip, sharing, permissionDenied, onAllow, onSharingChange) { addressOf = it }
        }
    }
    ScreenFrame(
        stringResource(R.string.nearby_title), snackbar, modifier, subtitle = trip.title, onBack = onBack,
        actions = { JourneyIconButton(JourneyIcons.Locate, stringResource(R.string.nearby_refresh), onLocate, enabled = state.allowed) },
    ) {
        if (fold.posture == FoldPosture.TABLETOP) {
            TabletopPanes(
                fold,
                top = { map(Modifier.fillMaxSize()) },
                bottom = {
                    Column(Modifier.fillMaxSize()) {
                        TripTabs(TripTab.NEARBY, onTab)
                        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(bottom = LocalFloatingSpace.current)) { guide() }
                    }
                },
                modifier = Modifier.fillMaxSize(),
            )
            return@ScreenFrame
        }
        TripTabs(TripTab.NEARBY, onTab)
        if (isWide()) {
            Row(Modifier.fillMaxSize().padding(top = 8.dp)) {
                Column(Modifier.weight(0.45f).fillMaxHeight().verticalScroll(rememberScrollState())) { guide() }
                map(Modifier.weight(0.55f).fillMaxHeight())
            }
        } else {
            Column(Modifier.fillMaxSize().padding(top = 8.dp).verticalScroll(rememberScrollState()).padding(bottom = LocalFloatingSpace.current)) {
                map(Modifier.fillMaxWidth().then(if (mapsEnabled) Modifier.height(280.dp) else Modifier.heightIn(min = 96.dp)))
                guide()
            }
        }
    }
    (state.cards + listOfNotNull(state.briefing) + state.nearby.map { it.first }).find { it.id == addressOf }?.let { LargeAddressSheet(it) { addressOf = null } }
}

@Composable
private fun Guide(
    state: NearbyState, trip: Trip, sharing: Boolean, permissionDenied: Boolean,
    onAllow: () -> Unit, onSharingChange: (Boolean) -> Unit, onAddress: (cardId: String) -> Unit,
) {
    val c = JourneyTheme.colors
    if (!state.online) OfflineBanner()
    if (!state.allowed) {
        JourneyCard(Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.nearby_permission), color = c.text, style = JourneyType.body)
            JourneyButton(
                stringResource(if (permissionDenied) R.string.nearby_permission_settings else R.string.nearby_permission_allow),
                onAllow, Modifier.fillMaxWidth().padding(top = 12.dp), JourneyButtonStyle.Secondary, JourneyIcons.Locate,
            )
        }
    }
    state.departure?.let { DepartureCard(it, state.now) }
    state.briefing?.let { card ->
        Column {
            SectionHeader(stringResource(R.string.nearby_briefing))
            JourneyCard(Modifier.fillMaxWidth(), padded = false) {
                ListRow(
                    card.title,
                    subtitle = listOfNotNull(card.bookingRef?.let { stringResource(R.string.card_booking, it) }, card.placeNameLocal, card.address).joinToString("\n").ifEmpty { null },
                    icon = card.icon(),
                    subtitleLines = Int.MAX_VALUE,
                    onClickLabel = stringResource(R.string.card_local_address_show),
                    onClick = { onAddress(card.id) },
                )
            }
        }
    }
    Column {
        SectionHeader(stringResource(R.string.nearby_places))
        if (state.nearby.isEmpty()) {
            Text(
                stringResource(if (state.location == null) R.string.nearby_locating else R.string.nearby_places_none),
                color = c.textSub, style = JourneyType.sub,
            )
        } else {
            JourneyCard(Modifier.fillMaxWidth(), padded = false) {
                state.nearby.forEach { (card, distance) ->
                    ListRow(
                        card.title,
                        subtitle = listOfNotNull(stringResource(R.string.nearby_distance_m, distance.toInt()), cardLine(card), card.notes).joinToString(" · "),
                        icon = card.icon(),
                        subtitleLines = 2,
                        onClickLabel = stringResource(R.string.card_local_address_show),
                        onClick = { onAddress(card.id) },
                    )
                }
            }
        }
    }
    JourneyCard(Modifier.fillMaxWidth(), padded = false) {
        val label = stringResource(R.string.nearby_share)
        ListRow(
            label,
            subtitle = stringResource(
                when {
                    !trip.onServer -> R.string.nearby_share_unsent
                    !state.precise -> R.string.nearby_share_permission
                    else -> R.string.nearby_share_message
                },
            ),
            icon = JourneyIcons.Users,
            subtitleLines = Int.MAX_VALUE,
            trailing = {
                Switch(
                    checked = sharing && trip.liveShareOn,
                    onCheckedChange = onSharingChange,
                    modifier = Modifier.testTag("share").semantics { contentDescription = label },
                    enabled = trip.onServer && state.precise,
                )
            },
        )
        state.partner?.let { PartnerRow(it) }
    }
}

/** 남은 시간을 가장 크게 쓴다. */
@Composable
private fun DepartureCard(departure: Departure, now: Instant) {
    val c = JourneyTheme.colors
    val card = departure.card
    val left = NearbyPlan.minutesLeft(departure.leaveAt, now)
    JourneyCard(Modifier.fillMaxWidth().testTag("departure")) {
        Text(stringResource(R.string.nearby_departure), color = c.textSub, style = JourneyType.sub)
        if (left != null) {
            Text(
                when {
                    left <= 0 -> stringResource(R.string.nearby_departure_now)
                    left < 60 -> stringResource(R.string.nearby_departure_minutes, left.toInt())
                    else -> stringResource(R.string.nearby_departure_hours, (left / 60).toInt(), (left % 60).toInt())
                },
                color = c.text, style = JourneyType.titleLg,
            )
        }
        Text(card.title, Modifier.padding(top = 4.dp), color = c.text, style = JourneyType.bodyStrong)
        val platform = (card.details as? CardDetails.Transit)?.value?.depPlatform
        val line = listOfNotNull(
            TimeText.hourMinute(departure.leaveAt, card.timezone)?.let { stringResource(R.string.nearby_departure_at, it) },
            platform?.takeIf { it.isNotBlank() }?.let { stringResource(R.string.card_platform, it) },
        ).joinToString(" · ")
        if (line.isNotEmpty()) Text(line, color = c.textSub, style = JourneyType.sub)
    }
}

@Composable
private fun PartnerRow(partner: PartnerPresenceData) {
    ListRow(
        partner.username.value,
        subtitle = listOfNotNull(
            // 상대 기기가 배터리 값을 보내지 않으면 쓰지 않는다.
            partner.location?.batteryPct?.let { stringResource(R.string.nearby_partner_battery, it) },
            TimeText.hourMinute(partner.updatedAt, ZoneId.systemDefault().id)?.let { stringResource(R.string.nearby_partner_updated, it) },
        ).joinToString(" · ").ifEmpty { null },
        icon = JourneyIcons.User,
        subtitleLines = Int.MAX_VALUE,
        trailing = {
            StatusPill(
                stringResource(if (partner.online) R.string.nearby_partner_online else R.string.nearby_partner_offline),
                tone = if (partner.online) StatusTone.Success else StatusTone.Neutral,
            )
        },
    )
}
