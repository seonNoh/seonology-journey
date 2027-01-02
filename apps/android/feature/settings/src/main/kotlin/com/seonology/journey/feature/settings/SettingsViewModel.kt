package com.seonology.journey.feature.settings

import android.content.Context
import android.content.pm.PackageManager
import androidx.annotation.StringRes
import androidx.compose.runtime.Immutable
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.CalendarConnection
import com.seonology.journey.api.model.CalendarListEntry
import com.seonology.journey.api.model.CalendarPatchRequest
import com.seonology.journey.api.model.FailedJob
import com.seonology.journey.api.model.UserSettings
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.location.LocationGuide
import com.seonology.journey.core.location.TrackSettings
import com.seonology.journey.core.media.OriginalPolicy
import com.seonology.journey.core.media.UploadPreferences
import com.seonology.journey.core.media.UploadSettings
import com.seonology.journey.core.model.ActiveTrip
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.pages
import com.seonology.journey.core.notify.PushRegistrar
import com.seonology.journey.core.sync.SyncOutcome
import dagger.hilt.android.lifecycle.HiltViewModel
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.time.LocalDate
import java.time.LocalTime
import javax.inject.Inject

/** `:app`이 `BuildConfig`의 값으로 제공한다. [webBase]는 `https://journey.seonology.com`처럼 끝에 `/`가 없는 주소이다. */
data class SettingsConfig(val webBase: String)

@Immutable
data class TripOption(val id: String, val title: String, val startDate: String, val endDate: String)

@Immutable
sealed interface CalendarState {
    data object Loading : CalendarState

    /** 연결 상태를 받지 못함 */
    data object Unavailable : CalendarState
    data object NotConnected : CalendarState

    /** [calendars]가 null이면 목록만 받지 못한 것이다. */
    data class Connected(val email: String, val targetId: String, val syncOn: Boolean, val calendars: List<CalendarListEntry>?) : CalendarState
}

@Immutable
sealed interface JobsState {
    data object Loading : JobsState
    data object Unavailable : JobsState
    data class Loaded(val jobs: List<FailedJob>) : JobsState
}

/** [mode]는 계정의 설정을 받기 전에는 null이다. [recordingTrip]은 지금 기록하는 여행이다. */
@Immutable
data class TrackState(val mode: UserSettings.TrackMode? = null, val recordingTrip: String? = null)

enum class PushState { Unsupported, Waiting, Registered }

@Immutable
sealed interface SignOutState {
    /** 남은 것이 없을 때의 확인 */
    data object Confirm : SignOutState
    data class Choose(val unsent: Unsent, val problem: SendProblem? = null) : SignOutState
    data class Sending(val unsent: Unsent) : SignOutState
    data object Finishing : SignOutState
}

@Immutable
data class SettingsState(
    val account: Account? = null,
    val theme: ThemeMode = ThemeMode.SYSTEM,
    val hideAmounts: Boolean = false,
    val ledgerLock: Boolean = false,
    val notify: NotifySettings? = null,
    val push: PushState = PushState.Waiting,
    val uploads: UploadPreferences = UploadPreferences(),
    val track: TrackState = TrackState(),
    val trips: List<TripOption> = emptyList(),
    val tripId: String? = null,
    val calendar: CalendarState = CalendarState.Loading,
    val jobs: JobsState = JobsState.Loading,
    val trash: List<DeletedTrip> = emptyList(),
    val lastSyncAt: Long? = null,
    val syncing: Boolean = false,
    val waiting: Int = 0,
    val signOut: SignOutState? = null,
    val version: String = "",
) {
    val trip: TripOption? get() = trips.find { it.id == tripId }
}

/** 화면에서 할 수 있는 일. 시험에서는 빈 구현을 넣는다. */
interface SettingsActions {
    fun setTheme(mode: ThemeMode) = Unit
    fun setHideAmounts(hide: Boolean) = Unit
    fun setLedgerLock(on: Boolean) = Unit
    fun setNotify(kind: String, on: Boolean) = Unit
    fun setQuiet(from: LocalTime?, to: LocalTime?) = Unit
    fun setAutoUpload(on: Boolean) = Unit
    fun setPhotosWifiOnly(on: Boolean) = Unit
    fun setOriginals(policy: OriginalPolicy) = Unit
    fun setTrackMode(mode: UserSettings.TrackMode) = Unit
    fun selectTrip(id: String) = Unit
    fun setCalendarSync(on: Boolean) = Unit
    fun setTargetCalendar(id: String) = Unit
    fun syncCalendar() = Unit
    fun reload() = Unit
    fun retryJob(id: String) = Unit
    fun restoreTrip(id: String) = Unit
    fun syncNow() = Unit
    fun askSignOut() = Unit
    fun sendThenSignOut() = Unit
    fun signOut() = Unit
    fun closeSignOut() = Unit
}

@HiltViewModel
class SettingsViewModel @Inject constructor(
    @ApplicationContext context: Context,
    private val saved: SavedStateHandle,
    private val api: JourneyApi,
    private val preferences: UserPreferences,
    private val accounts: AccountStore,
    private val trash: TripTrash,
    private val sync: SyncStatus,
    private val session: SignOut,
    private val push: PushRegistrar,
    private val guide: LocationGuide,
    private val uploads: UploadSettings,
    private val track: TrackSettings,
    val config: SettingsConfig,
    trips: TripDao,
    outbox: OutboxDao,
) : ViewModel(), SettingsActions {
    /** 서버에서 받아 저장하지 않는 값과 진행 상태 */
    private data class Remote(
        val calendar: CalendarState = CalendarState.Loading,
        val jobs: JobsState = JobsState.Loading,
        val syncing: Boolean = false,
        val signOut: SignOutState? = null,
        val pushDevice: String? = null,
    )

    private val remote = MutableStateFlow(Remote(pushDevice = push.deviceId()))
    private val version = versionOf(context)
    private val notices = Channel<Int>(4, BufferOverflow.DROP_OLDEST)

    /** 화면 아래에 잠깐 표시할 문구 */
    val messages: Flow<Int> = notices.receiveAsFlow()

    private val options = trips.observeAll().map { rows -> rows.sortedByDescending { it.startDate } }
    private val tripId: Flow<String?> = combine(options, saved.getStateFlow<String?>(KEY_TRIP, null)) { rows, chosen ->
        chosen?.takeIf { id -> rows.any { it.id == id } } ?: ActiveTrip.select(rows, LocalDate.now())?.id
    }.distinctUntilChanged()

    private data class Own(val account: Account?, val theme: ThemeMode, val hideAmounts: Boolean, val ledgerLock: Boolean, val notify: NotifySettings?)

    private val own = combine(accounts.account, preferences.theme, preferences.hideAmounts, preferences.ledgerLock, preferences.notify, ::Own)
    private val tripList = combine(options, tripId) { rows, id -> rows.map { TripOption(it.id, it.title, it.startDate, it.endDate) } to id }

    private val recording = combine(uploads.state, combine(track.mode, track.recordingTrip, ::TrackState), ::Pair)

    private data class Progress(val trash: List<DeletedTrip>, val lastAt: Long?, val waiting: Int)

    private val progress = combine(trash.items, sync.lastAt, outbox.observeWaiting(), ::Progress)

    val state: StateFlow<SettingsState> = combine(own, tripList, recording, progress, remote) { own, (rows, id), (uploads, track), progress, remote ->
        SettingsState(
            account = own.account,
            theme = own.theme,
            hideAmounts = own.hideAmounts,
            ledgerLock = own.ledgerLock,
            notify = own.notify,
            push = when {
                !push.available -> PushState.Unsupported
                remote.pushDevice == null -> PushState.Waiting
                else -> PushState.Registered
            },
            uploads = uploads,
            track = track,
            trips = rows,
            tripId = id,
            calendar = remote.calendar,
            jobs = remote.jobs,
            trash = progress.trash,
            lastSyncAt = progress.lastAt,
            syncing = remote.syncing,
            waiting = progress.waiting,
            signOut = remote.signOut,
            version = version,
        )
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), SettingsState(version = version))

    private var loading: Job? = null
    private var sending: Job? = null

    init {
        viewModelScope.launch { tripId.drop(1).collectLatest { loadJobs(it) } } // 처음 값은 [reload]가 읽는다
    }

    /** 화면이 나올 때마다 부른다. 웹에서 캘린더를 연결하고 돌아온 경우도 여기서 반영된다. */
    override fun reload() {
        loading?.cancel()
        loading = viewModelScope.launch {
            launch { loadAccount() }
            launch {
                push.registerCurrent()
                remote.update { it.copy(pushDevice = push.deviceId()) }
            }
            launch { loadJobs(tripId.first()) }
        }
    }

    /** 권한을 허용하거나 거둔 뒤에 부른다. */
    fun permissionsChanged() {
        viewModelScope.launch { guide.sync() }
    }

    private suspend fun loadAccount() {
        val me = attempt { api.me() }
        if (me == null) {
            remote.update { if (it.calendar is CalendarState.Connected) it else it.copy(calendar = CalendarState.Unavailable) }
            return
        }
        accounts.save(Account(me.displayName, me.username.value))
        val connection = me.calendarConnection
        if (connection == null) remote.update { it.copy(calendar = CalendarState.NotConnected) } else showCalendar(connection, loadCalendars())
    }

    private suspend fun loadCalendars() = attempt { pages({ it.nextCursor }) { cursor -> api.listCalendars(cursor) }.toList().flatMap { it.items } }

    private fun showCalendar(connection: CalendarConnection, calendars: List<CalendarListEntry>?) = remote.update {
        it.copy(calendar = CalendarState.Connected(connection.googleEmail, connection.targetCalendarId, connection.syncEnabled, calendars))
    }

    private suspend fun loadJobs(trip: String?) {
        if (trip == null) return remote.update { it.copy(jobs = JobsState.Loaded(emptyList())) }
        val jobs = attempt { pages({ it.nextCursor }) { cursor -> api.listFailedJobs(trip, cursor) }.toList().flatMap { it.items } }
        remote.update { it.copy(jobs = jobs?.let(JobsState::Loaded) ?: JobsState.Unavailable) }
    }

    override fun setTheme(mode: ThemeMode) = edit { preferences.setTheme(mode) }
    override fun setHideAmounts(hide: Boolean) = edit { preferences.setHideAmounts(hide) }
    override fun setLedgerLock(on: Boolean) = edit { preferences.setLedgerLock(on) }
    override fun setNotify(kind: String, on: Boolean) = edit {
        preferences.setNotify(kind, on)
        guide.sync() // 근처 알림을 끄면 등록한 지오펜스도 지운다
    }

    override fun setQuiet(from: LocalTime?, to: LocalTime?) = edit { preferences.setQuiet(from, to) }

    /** 사진 권한은 화면이 먼저 요청한다. 모든 사진과 위치를 읽을 수 없으면 켜지지 않는다. */
    override fun setAutoUpload(on: Boolean) = edit { if (!uploads.setAuto(on)) tell(R.string.uploads_auto_denied) }
    override fun setPhotosWifiOnly(on: Boolean) = edit { uploads.setPhotosWifiOnly(on) }
    override fun setOriginals(policy: OriginalPolicy) = edit { uploads.setOriginals(policy) }

    /** 위치 권한은 화면이 먼저 요청한다. 허용하지 않으면 [trackDenied]를 부른다. */
    override fun setTrackMode(mode: UserSettings.TrackMode) = edit { track.setMode(mode) }
    fun trackDenied() = tell(R.string.track_denied)

    fun setLocale(language: AppLanguage) = edit { preferences.setLocale(language) }

    private fun edit(block: suspend () -> Unit) {
        viewModelScope.launch { block() }
    }

    override fun selectTrip(id: String) {
        saved[KEY_TRIP] = id
        remote.update { it.copy(jobs = JobsState.Loading) }
    }

    override fun setCalendarSync(on: Boolean) = patchCalendar(CalendarPatchRequest(syncEnabled = on))
    override fun setTargetCalendar(id: String) = patchCalendar(CalendarPatchRequest(targetCalendarId = id))

    private fun patchCalendar(body: CalendarPatchRequest) = edit {
        val connection = attempt { api.patchCalendar(body) }
        if (connection == null) {
            tell(R.string.settings_failed)
        } else {
            showCalendar(connection, (remote.value.calendar as? CalendarState.Connected)?.calendars ?: loadCalendars())
            tell(R.string.settings_saved)
        }
    }

    override fun syncCalendar() = edit {
        val trip = tripId.first() ?: return@edit
        tell(if (attempt { api.syncCalendar(trip) }?.isSuccessful == true) R.string.calendar_sync_requested else R.string.settings_failed)
    }

    override fun retryJob(id: String) = edit {
        val trip = tripId.first() ?: return@edit
        val accepted = attempt { api.retryJob(trip, id) }?.isSuccessful == true
        tell(if (accepted) R.string.jobs_retried else R.string.settings_failed)
        if (accepted) loadJobs(trip)
    }

    override fun restoreTrip(id: String) = edit {
        tell(
            when (trash.restore(id)) {
                RestoreResult.Restored -> R.string.trash_restored
                RestoreResult.Gone -> R.string.trash_gone
                RestoreResult.Offline -> R.string.settings_offline
                RestoreResult.Failed -> R.string.settings_failed
            },
        )
    }

    override fun syncNow() {
        if (remote.value.syncing) return
        viewModelScope.launch {
            remote.update { it.copy(syncing = true) }
            try {
                when (sync.syncNow()) {
                    SyncOutcome.Done -> tell(R.string.sync_done)
                    SyncOutcome.SignedOut -> tell(R.string.sync_login_expired)
                    is SyncOutcome.RetryIn -> tell(R.string.sync_failed)
                }
            } finally {
                remote.update { it.copy(syncing = false) }
            }
        }
    }

    override fun askSignOut() = edit {
        val unsent = session.unsent().first()
        show(if (unsent.isEmpty) SignOutState.Confirm else SignOutState.Choose(unsent))
    }

    override fun sendThenSignOut() {
        if (sending?.isActive == true) return
        sending = viewModelScope.launch {
            show(SignOutState.Sending(session.unsent().first()))
            val counts = launch {
                session.unsent().collect { left -> remote.update { if (it.signOut is SignOutState.Sending) it.copy(signOut = SignOutState.Sending(left)) else it } }
            }
            val problem = session.send()
            counts.cancel()
            if (problem == null) finish() else show(SignOutState.Choose(session.unsent().first(), problem))
        }
    }

    override fun signOut() = edit { finish() }

    private suspend fun finish() {
        show(SignOutState.Finishing)
        session.finish()
        show(null)
    }

    override fun closeSignOut() {
        if (remote.value.signOut == SignOutState.Finishing) return
        sending?.cancel()
        show(null)
    }

    private fun show(state: SignOutState?) = remote.update { it.copy(signOut = state) }

    private fun tell(@StringRes message: Int) {
        notices.trySend(message)
    }

    private suspend fun <T> attempt(block: suspend () -> T): T? = try {
        block()
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        null
    }

    private companion object {
        const val KEY_TRIP = "trip"

        fun versionOf(context: Context): String = try {
            context.packageManager.getPackageInfo(context.packageName, 0).versionName.orEmpty()
        } catch (_: PackageManager.NameNotFoundException) {
            ""
        }
    }
}
