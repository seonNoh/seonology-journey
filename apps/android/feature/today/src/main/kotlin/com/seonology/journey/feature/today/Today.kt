package com.seonology.journey.feature.today

import android.content.Context
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.material3.adaptive.currentWindowAdaptiveInfoV2
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.core.auth.AuthManager
import com.seonology.journey.core.auth.AuthStatus
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.PlanCardDao
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIcon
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
import com.seonology.journey.core.designsystem.SyncBadge
import com.seonology.journey.core.designsystem.SyncBadgeState
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.feature.today.review.ReviewCounts
import com.seonology.journey.feature.today.review.ReviewInbox
import dagger.hilt.android.lifecycle.HiltViewModel
import dagger.hilt.android.qualifiers.ApplicationContext
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import javax.inject.Inject
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import com.seonology.journey.core.designsystem.R as Design

@Serializable
data object TodayKey : NavKey

data class TodayState(
    val date: LocalDate,
    val next: List<NextPlan> = emptyList(),
    val trips: List<UpcomingTrip> = emptyList(),
    val online: Boolean = true,
    /** 로그인이 만료됐다. 저장된 자료는 그대로 보여 준다. */
    val reauth: Boolean = false,
    val waiting: Int = 0,
    val problems: Int = 0,
    /** 확인할 항목. 없으면 카드를 보여 주지 않는다. */
    val review: ReviewCounts = ReviewCounts(),
)

/** 서버의 `/today`를 부르지 않고 휴대폰에 저장된 자료만 읽는다. 인터넷이 없어도 같은 화면이 나온다. */
@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel
class TodayViewModel @Inject constructor(
    @ApplicationContext context: Context,
    trips: TripDao,
    cards: PlanCardDao,
    outbox: OutboxDao,
    auth: AuthManager,
    inbox: ReviewInbox,
) : ViewModel() {
    init {
        viewModelScope.launch { inbox.identify() }
    }

    /** 분이 바뀔 때마다 지난 일정을 빼고 남은 날을 다시 센다. */
    private val minutes = flow {
        while (true) {
            emit(Instant.now())
            delay(MINUTE_MS - System.currentTimeMillis() % MINUTE_MS)
        }
    }

    private val plans = minutes.flatMapLatest { now ->
        combine(trips.observeAll(), cards.observeUpcoming(now.toEpochMilli(), READ_COUNT)) { tripRows, cardRows ->
            TodayState(
                date = now.atZone(ZoneId.systemDefault()).toLocalDate(),
                next = TodayModel.next(cardRows, now),
                trips = TodayModel.trips(tripRows, now),
            )
        }
    }

    val state: StateFlow<TodayState?> = combine(
        plans,
        context.online(),
        auth.status.map { it == AuthStatus.ReauthRequired },
        outbox.observeWaiting(),
        outbox.observeProblems().map { it.size },
    ) { plan, online, reauth, waiting, problems ->
        plan.copy(online = online, reauth = reauth, waiting = waiting, problems = problems)
    }.combine(inbox.counts) { today, review -> today.copy(review = review) }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    private companion object {
        const val MINUTE_MS = 60_000L

        /** 후보를 뺀 뒤에도 [TodayModel.NEXT_COUNT]건이 남도록 넉넉히 읽는다. */
        const val READ_COUNT = 20
    }
}

/**
 * @param onLogin 「다시 로그인」. `:app`이 로그인 화면을 연다.
 * @param onOpenTrips 여행 목록
 * @param onOpenReview 확인함. `:app`이 `ReviewKey`를 연다.
 * @param onOpenSettings 설정. 600dp 미만의 아래 막대에는 설정이 없어 머리글의 프로필로 연다.
 */
@Composable
fun TodayRoute(
    onOpenTrip: (tripId: String) -> Unit = {},
    onOpenCard: (tripId: String, cardId: String) -> Unit = { _, _ -> },
    onOpenTrips: () -> Unit = {},
    onLogin: () -> Unit = {},
    onOpenReview: () -> Unit = {},
    onOpenSettings: () -> Unit = {},
    viewModel: TodayViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    state?.let {
        TodayScreen(
            it, onOpenTrip = onOpenTrip, onOpenCard = onOpenCard, onOpenTrips = onOpenTrips, onLogin = onLogin, onOpenReview = onOpenReview,
            onOpenSettings = onOpenSettings,
        )
    }
}

/** 다음 일정, 다가오는 여행, 출발까지 남은 날. 넓은 화면에서는 일정과 여행을 나란히 둔다. */
@Composable
fun TodayScreen(
    state: TodayState,
    modifier: Modifier = Modifier,
    onOpenTrip: (tripId: String) -> Unit = {},
    onOpenCard: (tripId: String, cardId: String) -> Unit = { _, _ -> },
    onOpenTrips: () -> Unit = {},
    onLogin: () -> Unit = {},
    onOpenReview: () -> Unit = {},
    onOpenSettings: () -> Unit = {},
) {
    val wide = currentWindowAdaptiveInfoV2().windowSizeClass.isWidthAtLeastBreakpoint(600)
    Column(
        modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(JourneySpace.page).padding(bottom = LocalFloatingSpace.current),
        verticalArrangement = Arrangement.spacedBy(JourneySpace.section),
    ) {
        TodayHeader(state, onOpenSettings.takeIf { !wide })
        if (!state.online) OfflineBanner(waiting = state.waiting)
        if (state.reauth) ReauthCard(onLogin)
        if (wide) {
            Row(horizontalArrangement = Arrangement.spacedBy(JourneySpace.section)) {
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(JourneySpace.section)) {
                    NextSection(state, onOpenCard)
                    if (state.review.total > 0) ReviewCountCard(state.review, onOpenReview)
                }
                TripsSection(state, onOpenTrip, onOpenTrips, Modifier.weight(1f))
            }
        } else {
            NextSection(state, onOpenCard)
            if (state.review.total > 0) ReviewCountCard(state.review, onOpenReview)
            TripsSection(state, onOpenTrip, onOpenTrips)
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun TodayHeader(state: TodayState, onOpenSettings: (() -> Unit)?) {
    val c = JourneyTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val sameYear = state.date.year == LocalDate.now().year
    val pattern = stringResource(if (sameYear) R.string.today_date_pattern else R.string.today_date_pattern_year)
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(state.date.format(DateTimeFormatter.ofPattern(pattern, locale)), color = c.textSub, style = JourneyType.sub)
                Text(stringResource(Design.string.nav_today), Modifier.semantics { heading() }, color = c.text, style = JourneyType.titleLg)
            }
            if (onOpenSettings != null) {
                JourneyIconButton(JourneyIcons.User, stringResource(Design.string.nav_settings), onOpenSettings, Modifier.testTag("today-settings"))
            }
        }
        // 인터넷이 없을 때의 대기 건수는 바로 아래의 안내에 나온다.
        val waiting = if (state.online) state.waiting else 0
        if (waiting > 0 || state.problems > 0) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                if (waiting > 0) SyncBadge(SyncBadgeState.Pending, count = waiting)
                if (state.problems > 0) SyncBadge(SyncBadgeState.Attention, count = state.problems)
            }
        }
    }
}

@Composable
private fun ReauthCard(onLogin: () -> Unit) {
    JourneyCard(Modifier.fillMaxWidth()) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(stringResource(R.string.today_reauth_title), style = JourneyType.title)
            Text(stringResource(R.string.today_reauth_message), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
            JourneyButton(stringResource(R.string.today_reauth_action), onLogin, Modifier.fillMaxWidth(), icon = JourneyIcons.Login)
        }
    }
}

@Composable
private fun NextSection(state: TodayState, onOpenCard: (String, String) -> Unit, modifier: Modifier = Modifier) {
    Column(modifier) {
        SectionHeader(stringResource(R.string.today_next))
        JourneyCard(Modifier.fillMaxWidth(), padded = false) {
            if (state.next.isEmpty()) {
                ListRow(stringResource(R.string.today_next_empty), icon = JourneyIcons.Calendar)
            }
            state.next.forEach { plan ->
                ListRow(
                    title = plan.title,
                    subtitle = listOfNotNull(
                        "${dayLabel(plan)} ${TimeText.hourMinute(plan.startAt, plan.timezone).orEmpty()}".trim(),
                        plan.place,
                    ).joinToString(" · "),
                    icon = plan.category.icon(),
                    onClick = { onOpenCard(plan.tripId, plan.cardId) },
                )
            }
        }
    }
}

@Composable
private fun dayLabel(plan: NextPlan): String = when (plan.inDays) {
    0 -> stringResource(R.string.today_day_today)
    1 -> stringResource(R.string.today_day_tomorrow)
    else -> {
        val date = plan.date.toString()
        "${TimeText.monthDay(date)} (${TimeText.weekday(date, LocalConfiguration.current.locales[0])})"
    }
}

/** 확인할 항목의 건수. 누르면 확인함을 연다. */
@Composable
private fun ReviewCountCard(review: ReviewCounts, onClick: () -> Unit) {
    val c = JourneyTheme.colors
    JourneyCard(Modifier.fillMaxWidth(), onClick = onClick) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            JourneyIcon(JourneyIcons.Receipt, contentDescription = null, size = 20.dp, tint = c.brandText)
            Text(stringResource(R.string.today_review), color = c.textSub, style = JourneyType.sub)
        }
        Text(stringResource(R.string.today_review_count, review.total), color = c.text, style = JourneyType.title)
        Text(
            listOfNotNull(
                if (review.receipts > 0) stringResource(R.string.today_review_receipts, review.receipts) else null,
                if (review.transactions > 0) stringResource(R.string.today_review_transactions, review.transactions) else null,
                if (review.visits > 0) stringResource(R.string.today_review_visits, review.visits) else null,
                if (review.cards > 0) stringResource(R.string.today_review_cards, review.cards) else null,
                if (review.failed > 0) stringResource(R.string.today_review_failed, review.failed) else null,
            ).joinToString(" · "),
            color = c.textSub,
            style = JourneyType.sub,
        )
    }
}

@Composable
private fun TripsSection(state: TodayState, onOpenTrip: (String) -> Unit, onOpenTrips: () -> Unit, modifier: Modifier = Modifier) {
    Column(modifier, verticalArrangement = Arrangement.spacedBy(12.dp)) {
        SectionHeader(
            stringResource(R.string.today_trips),
            actionLabel = stringResource(R.string.today_trips_all).takeIf { state.trips.isNotEmpty() },
            onAction = onOpenTrips,
        )
        val first = state.trips.firstOrNull()
        if (first == null) {
            EmptyState(
                stringResource(R.string.today_trips_empty),
                description = stringResource(R.string.today_trips_empty_message),
                icon = JourneyIcons.Trips,
                actionLabel = stringResource(R.string.today_trips_create),
                onAction = onOpenTrips,
            )
            return@Column
        }
        CountdownCard(first) { onOpenTrip(first.id) }
        val rest = state.trips.drop(1)
        if (rest.isNotEmpty()) {
            JourneyCard(Modifier.fillMaxWidth(), padded = false) {
                rest.forEach { trip ->
                    ListRow(
                        title = trip.title,
                        subtitle = TimeText.range(trip.startDate, trip.endDate),
                        icon = JourneyIcons.Trips,
                        trailing = { StatusPill(phaseLabel(trip.phase)) },
                        onClick = { onOpenTrip(trip.id) },
                    )
                }
            }
        }
    }
}

/** 가장 가까운 여행. 출발까지 남은 날을 크게 적는다. */
@Composable
private fun CountdownCard(trip: UpcomingTrip, onClick: () -> Unit) {
    val c = JourneyTheme.colors
    JourneyCard(Modifier.fillMaxWidth(), onClick = onClick) {
        Text(trip.title, color = c.text, style = JourneyType.title)
        Text(TimeText.range(trip.startDate, trip.endDate), color = c.textSub, style = JourneyType.sub)
        val phase = trip.phase
        if (phase is TripPhase.Before && phase.days > 0) {
            Text(stringResource(R.string.today_until_departure), Modifier.padding(top = 12.dp), color = c.textSub, style = JourneyType.sub)
            Text(stringResource(R.string.today_days, phase.days), color = c.text, style = JourneyType.titleLg)
        } else {
            StatusPill(phaseLabel(phase), Modifier.padding(top = 12.dp), tone = StatusTone.Brand)
        }
    }
}

@Composable
private fun phaseLabel(phase: TripPhase): String = when (phase) {
    is TripPhase.Before -> if (phase.days == 0) stringResource(R.string.today_departure_day) else stringResource(R.string.today_days_left, phase.days)
    is TripPhase.During -> stringResource(R.string.today_trip_day, phase.day)
}

private fun CardCategory.icon(): Int = when (this) {
    CardCategory.SCHEDULE -> JourneyIcons.Ticket
    CardCategory.TRANSIT -> JourneyIcons.Train
    CardCategory.LODGING -> JourneyIcons.Bed
    CardCategory.DINING -> JourneyIcons.Food
    CardCategory.VISIT_CANDIDATE -> JourneyIcons.Places
    CardCategory.ETC -> JourneyIcons.Bookmark
}
