package com.seonology.journey.ui

import android.app.Application
import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.JourneyApplication
import com.seonology.journey.api.model.CalendarListEntry
import com.seonology.journey.api.model.CalendarPatchRequest
import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.FailedJob
import com.seonology.journey.api.model.TripCreateRequest
import com.seonology.journey.api.model.Checklist
import com.seonology.journey.api.model.ChecklistPatchRequest
import com.seonology.journey.api.model.ExpensePage
import com.seonology.journey.api.model.HereContext
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.auth.LoginMethod
import com.seonology.journey.data.LocalMedia
import com.seonology.journey.data.local.MapThumbnailEntity
import com.seonology.journey.data.local.UploadEntity
import com.seonology.journey.data.remote.ApiFailure
import com.seonology.journey.location.LocationGuide
import com.seonology.journey.location.LocationShareService
import com.seonology.journey.session.SignOutReason
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import java.io.File
import java.time.LocalDate

/** 갤러리 보기 축(설계서 6.6). */
enum class GalleryAxis(val label: String) {
    BY_DAY("일자·동선별"),
    BY_PLACE("도시·장소별"),
    BY_THEME("AI 테마별"),
    BEST("베스트 컷"),
}

enum class GalleryScope(val label: String) { CURRENT("진행·예정"), ARCHIVE("아카이브") }

/** 베스트 컷 축의 보기: 연사 대표 컷, 즐겨찾기, 서버가 고른 하이라이트. */
enum class BestView { BURST, FAVORITE, HIGHLIGHT }

/** 보기 축별 추가 조건: AI 테마의 장면·자연어 검색어, 베스트 컷의 보기. */
data class GalleryFilter(val scene: String? = null, val query: String? = null, val best: BestView = BestView.BURST)

/** 새 여정 입력값. 국가는 설계서 스키마의 KR·JP·OTHER 가운데 고른다. */
data class NewTrip(val title: String, val startDate: String, val endDate: String, val countries: List<CountryCode>)

@OptIn(ExperimentalCoroutinesApi::class)
class AppViewModel(app: Application) : AndroidViewModel(app) {
    private val container = (app as JourneyApplication).container
    private val repo = container.repository
    private val auth = container.auth

    val signedIn: StateFlow<Boolean> = auth.signedIn

    private val _loginError = MutableStateFlow<String?>(null)
    val loginError = _loginError.asStateFlow()

    private val _syncFailure = MutableStateFlow<ApiFailure?>(null)
    val syncFailure = _syncFailure.asStateFlow()

    private val _syncing = MutableStateFlow(false)
    val syncing = _syncing.asStateFlow()

    private val _online = MutableStateFlow(isOnline(app))
    val online = _online.asStateFlow()

    val me = repo.me.stateIn(viewModelScope, SharingStarted.Eagerly, null)
    val trips: StateFlow<List<Trip>> = repo.tripList.stateIn(viewModelScope, SharingStarted.Eagerly, emptyList())
    val selectedTrip: StateFlow<Trip?> = repo.selectedTrip().stateIn(viewModelScope, SharingStarted.Eagerly, null)
    val lastSyncedAt = repo.lastSyncedAt.stateIn(viewModelScope, SharingStarted.Eagerly, null)

    val days: StateFlow<List<TripDay>> = repo.selectedTripId
        .flatMapLatest { id -> if (id == null) flowOf(emptyList()) else repo.days(id) }
        .stateIn(viewModelScope, SharingStarted.Eagerly, emptyList())

    val cards: StateFlow<List<PlanCard>> = repo.selectedTripId
        .flatMapLatest { id -> if (id == null) flowOf(emptyList()) else repo.cards(id) }
        .stateIn(viewModelScope, SharingStarted.Eagerly, emptyList())

    val vouchers: StateFlow<List<LocalMedia>> = repo.selectedTripId
        .flatMapLatest { id -> if (id == null) flowOf(emptyList()) else repo.vouchers(id) }
        .stateIn(viewModelScope, SharingStarted.Eagerly, emptyList())

    val mapThumbnails: StateFlow<List<MapThumbnailEntity>> = repo.selectedTripId
        .flatMapLatest { id -> if (id == null) flowOf(emptyList()) else repo.mapThumbnails(id) }
        .stateIn(viewModelScope, SharingStarted.Eagerly, emptyList())

    val uploads: StateFlow<List<UploadEntity>> =
        container.db.uploads().observeAll().stateIn(viewModelScope, SharingStarted.Eagerly, emptyList())

    val partner = container.realtime.partner
    val realtimeConnected = container.realtime.connected

    private val _gallery = MutableStateFlow<List<LocalMedia>>(emptyList())
    val gallery = _gallery.asStateFlow()
    val cachedGallery = repo.gallery.stateIn(viewModelScope, SharingStarted.Eagerly, emptyList())

    private val hereLoader = HereLoader(viewModelScope) { tripId, lat, lng -> container.api.getHereContext(tripId, lat, lng) }
    val here: StateFlow<HereContext?> = hereLoader.here

    private val _expenses = MutableStateFlow<ExpensePage?>(null)
    val expenses = _expenses.asStateFlow()
    private val _checklists = MutableStateFlow<List<Checklist>>(emptyList())
    val checklists = _checklists.asStateFlow()
    private val _calendars = MutableStateFlow<List<CalendarListEntry>>(emptyList())
    val calendars = _calendars.asStateFlow()
    private val _failedJobs = MutableStateFlow<List<FailedJob>>(emptyList())
    val failedJobs = _failedJobs.asStateFlow()
    private val _settingsFailure = MutableStateFlow<ApiFailure?>(null)
    val settingsFailure = _settingsFailure.asStateFlow()

    private val _tripFormError = MutableStateFlow<String?>(null)
    val tripFormError = _tripFormError.asStateFlow()

    val sharing: StateFlow<Boolean> = container.share.on
    val pushAvailable: Boolean get() = container.push.available()

    private val networkCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            _online.value = true
        }

        override fun onLost(network: Network) {
            _online.value = isOnline(getApplication())
        }
    }

    /** MainActivity 가 onStart~onStop 사이에 있는지. */
    private var foreground = false

    init {
        app.getSystemService(ConnectivityManager::class.java).registerDefaultNetworkCallback(networkCallback)
        if (signedIn.value) refresh()
        // 화면이 떠 있는 동안 여정이 정해지거나 바뀌면(로그인 직후·여정 전환) 그 여정 방에 다시 붙는다.
        // 여정이 바뀌면 이전 여정으로 시작한 위치 공유를 멈춘다(새 여정에서는 다시 켠다).
        viewModelScope.launch {
            var previous: String? = null
            selectedTrip.map { it?.id }.distinctUntilChanged().collect { id ->
                if (previous != null && id != previous && sharing.value) setSharing(false)
                previous = id
                // 이전 여정의 현장 브리핑을 지우고 마지막 위치로 새 여정을 바로 다시 조회한다.
                hereLoader.onTrip(id)
                if (foreground && id != null) container.realtime.acquire(FOREGROUND_HOLDER, id)
            }
        }
        // 로그아웃(사용자·401·토큰 거부)이 끝나면 화면이 들고 있던 서버 자료도 비운다.
        viewModelScope.launch {
            signedIn.collect { on ->
                if (!on) {
                    _gallery.value = emptyList()
                    hereLoader.clear()
                    _expenses.value = null
                    _checklists.value = emptyList()
                    _calendars.value = emptyList()
                    _failedJobs.value = emptyList()
                    _syncFailure.value = null
                }
            }
        }
    }

    override fun onCleared() {
        getApplication<Application>().getSystemService(ConnectivityManager::class.java)
            .unregisterNetworkCallback(networkCallback)
    }

    suspend fun loginIntent(method: LoginMethod): Intent? = try {
        _loginError.value = null
        auth.loginIntent(method)
    } catch (e: Exception) {
        _loginError.value = "로그인 서버에 연결하지 못했습니다"
        null
    }

    fun completeLogin(data: Intent?) = viewModelScope.launch {
        try {
            auth.completeLogin(data)
            refresh()
            container.appScope.launch { container.push.registerCurrent() }
            // 로그아웃 동안 남겨 둔 업로드 대기열을 바로 이어서 올린다.
            com.seonology.journey.upload.UploadQueue.schedule(getApplication(), now = true)
        } catch (e: Exception) {
            // 사용자가 브라우저를 닫아 취소한 경우는 오류로 보이지 않는다.
            val canceled = e is net.openid.appauth.AuthorizationException &&
                e.code == net.openid.appauth.AuthorizationException.GeneralErrors.USER_CANCELED_AUTH_FLOW.code
            _loginError.value = if (canceled) null else "로그인을 마치지 못했습니다"
        }
    }

    fun refresh() = viewModelScope.launch {
        if (_syncing.value) return@launch
        _syncing.value = true
        try {
            repo.refresh()
            _syncFailure.value = null
            LocationGuide(getApplication()).sync()
        } catch (e: Exception) {
            // 401 은 API 클라이언트가 단일 종료 처리로 넘긴다.
            _syncFailure.value = ApiFailure.from(e)
        } finally {
            _syncing.value = false
        }
    }

    fun selectTrip(tripId: String) = viewModelScope.launch { repo.selectTrip(tripId) }

    fun loadGallery(scope: GalleryScope, axis: GalleryAxis, filter: GalleryFilter) = viewModelScope.launch {
        val tripId = if (scope == GalleryScope.CURRENT) selectedTrip.value?.id else null
        val highlight = axis == GalleryAxis.BEST && filter.best == BestView.HIGHLIGHT
        _gallery.value = try {
            if (highlight) {
                // 하이라이트는 여정 단위 API 다. 아카이브에서는 고른 여정이 없어 비운다.
                if (tripId == null) emptyList() else repo.highlights(tripId)
            } else {
                repo.refreshGallery(
                    tripId = tripId,
                    scene = if (axis == GalleryAxis.BY_THEME) filter.scene else null,
                    q = if (axis == GalleryAxis.BY_THEME) filter.query else null,
                    favorite = if (axis == GalleryAxis.BEST && filter.best == BestView.FAVORITE) true else null,
                    collapseBursts = if (axis == GalleryAxis.BEST) true else null,
                )
            }
        } catch (e: Exception) {
            if (highlight) emptyList() else cachedGallery.value.filter { tripId == null || it.item.tripId == tripId }
        }
    }

    /** 라이트박스 재생 원이 부른다. 새 주소를 받지 못하면 null. 401 은 API 클라이언트가 단일 종료 처리로 넘긴다. */
    suspend fun playableVideoUrl(item: com.seonology.journey.api.model.MediaItem): String? = try {
        repo.playableVideoUrl(item)
    } catch (e: kotlinx.coroutines.CancellationException) {
        throw e
    } catch (e: Exception) {
        null
    }

    fun loadHere(lat: Double, lng: Double) = hereLoader.onLocated(lat, lng)

    fun loadSettings() = viewModelScope.launch {
        val tripId = selectedTrip.value?.id
        try {
            if (tripId != null) {
                _expenses.value = container.api.listExpenses(tripId)
                _checklists.value = container.api.listChecklists(tripId).items
                _failedJobs.value = allFailedJobs(tripId)
            }
            if (me.value?.calendarConnection != null) {
                _calendars.value = allCalendars()
            }
            _settingsFailure.value = null
        } catch (e: Exception) {
            _settingsFailure.value = ApiFailure.from(e)
        }
    }

    fun toggleChecklist(item: Checklist) = viewModelScope.launch {
        runCatching {
            container.api.patchChecklist(item.id, ChecklistPatchRequest(version = item.version, isChecked = !item.isChecked))
        }.onSuccess { updated ->
            _checklists.value = _checklists.value.map { if (it.id == updated.id) updated else it }
        }.onFailure { _settingsFailure.value = ApiFailure.from(it) }
    }

    fun syncCalendar() = viewModelScope.launch {
        val tripId = selectedTrip.value?.id ?: return@launch
        runCatching { container.api.syncTripCalendar(tripId) }
    }

    private suspend fun allCalendars(): List<CalendarListEntry> {
        val out = mutableListOf<CalendarListEntry>()
        var cursor: String? = null
        do {
            val page = container.api.listGoogleCalendars(cursor = cursor, limit = PAGE_LIMIT)
            out += page.items
            cursor = page.nextCursor
        } while (cursor != null)
        return out
    }

    private suspend fun allFailedJobs(tripId: String): List<FailedJob> {
        val out = mutableListOf<FailedJob>()
        var cursor: String? = null
        do {
            val page = container.api.listFailedJobs(tripId, cursor = cursor, limit = PAGE_LIMIT)
            out += page.items
            cursor = page.nextCursor
        } while (cursor != null)
        return out
    }

    /** 대상 캘린더·동기화 켜짐을 바꾼다(`PATCH /api/v1/integrations/google-calendar`). */
    fun patchCalendar(targetCalendarId: String? = null, syncEnabled: Boolean? = null) = viewModelScope.launch {
        runCatching {
            container.api.patchGoogleCalendar(CalendarPatchRequest(targetCalendarId = targetCalendarId, syncEnabled = syncEnabled))
        }.onSuccess { connection ->
            repo.saveCalendarConnection(connection)
            _settingsFailure.value = null
        }.onFailure { _settingsFailure.value = ApiFailure.from(it) }
    }

    /** 실패 작업을 다시 대기열에 넣고 목록을 다시 받는다. */
    fun retryJob(job: FailedJob) = viewModelScope.launch {
        val tripId = selectedTrip.value?.id ?: return@launch
        try {
            val res = container.api.retryFailedJob(tripId, job.id)
            if (!res.isSuccessful) throw retrofit2.HttpException(res)
            _failedJobs.value = allFailedJobs(tripId)
            _settingsFailure.value = null
        } catch (e: Exception) {
            _settingsFailure.value = ApiFailure.from(e)
        }
    }

    /** 새 여정을 만든다. 성공하면 그 여정을 고르고 true. */
    suspend fun createTrip(form: NewTrip): Boolean {
        val title = form.title.trim()
        val start = runCatching { LocalDate.parse(form.startDate.trim()) }.getOrNull()
        val end = runCatching { LocalDate.parse(form.endDate.trim()) }.getOrNull()
        val error = when {
            title.isEmpty() -> "제목을 입력하세요"
            start == null || end == null -> "날짜를 2026-12-01 형식으로 입력하세요"
            end.isBefore(start) -> "종료일이 시작일보다 앞입니다"
            form.countries.isEmpty() -> "국가를 하나 이상 고르세요"
            else -> null
        }
        _tripFormError.value = error
        if (error != null || start == null || end == null) return false
        return try {
            repo.createTrip(
                TripCreateRequest(
                    title = title,
                    startDate = start.toString(),
                    endDate = end.toString(),
                    countries = form.countries.map { it.value },
                    timezone = timezoneFor(form.countries),
                ),
            )
            true
        } catch (e: Exception) {
            _tripFormError.value = when (ApiFailure.from(e)) {
                ApiFailure.Offline -> "오프라인이라 만들 수 없습니다"
                else -> "여정을 만들지 못했습니다"
            }
            false
        }
    }

    fun clearTripFormError() {
        _tripFormError.value = null
    }

    fun setSharing(on: Boolean) {
        val trip = selectedTrip.value
        container.share.set(on)
        if (on && trip != null && trip.liveShareOn) {
            LocationShareService.start(getApplication(), trip.id)
        } else {
            LocationShareService.stop(getApplication())
        }
    }

    fun acquireRealtime() {
        foreground = true
        selectedTrip.value?.id?.let { container.realtime.acquire(FOREGROUND_HOLDER, it) }
    }

    fun releaseRealtime() {
        foreground = false
        container.realtime.release(FOREGROUND_HOLDER)
    }

    fun enqueueCapture(file: File) = viewModelScope.launch {
        val tripId = selectedTrip.value?.id ?: repo.activeTripId() ?: return@launch
        container.uploads.enqueueFile(tripId, file, "image/jpeg")
    }

    fun newCaptureFile(): File = container.uploads.newCaptureFile()

    fun retryUploads() = viewModelScope.launch { container.uploads.retryFailed() }

    fun saveMapThumbnail(key: String, file: File) = viewModelScope.launch {
        val tripId = selectedTrip.value?.id ?: return@launch
        container.db.media().upsertThumbnail(MapThumbnailEntity(key, tripId, file.absolutePath, System.currentTimeMillis()))
    }

    /** 단일 종료 처리(SessionTerminator)로 로그아웃한다. 업로드 대기열은 남는다. */
    fun signOut() {
        container.signOut(SignOutReason.USER)
    }

    companion object {
        private const val FOREGROUND_HOLDER = "foreground"
        private const val PAGE_LIMIT = 100

        /**
         * 새 여정의 기준 시간대. 한국만이면 Asia/Seoul, 일본이 들어가면 Asia/Tokyo(웹과 같다),
         * 기타만 고르면 기기 시간대를 쓴다.
         */
        fun timezoneFor(countries: List<CountryCode>): String = when {
            CountryCode.JP in countries -> "Asia/Tokyo"
            CountryCode.KR in countries -> "Asia/Seoul"
            else -> java.time.ZoneId.systemDefault().id
        }

        fun isOnline(context: Context): Boolean {
            val cm = context.getSystemService(ConnectivityManager::class.java)
            val caps = cm.getNetworkCapabilities(cm.activeNetwork) ?: return false
            return caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
        }
    }
}
