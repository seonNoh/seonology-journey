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

/** 갤러리 보기 축(설계서 6.6). */
enum class GalleryAxis(val label: String) {
    BY_DAY("일자·동선별"),
    BY_PLACE("도시·장소별"),
    BY_THEME("AI 테마별"),
    BEST("베스트 컷"),
}

enum class GalleryScope(val label: String) { CURRENT("진행·예정"), ARCHIVE("아카이브") }

/** 보기 축별 추가 조건: AI 테마의 장면·자연어 검색어, 베스트 컷의 즐겨찾기 한정. */
data class GalleryFilter(val scene: String? = null, val query: String? = null, val favoriteOnly: Boolean = false)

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

    private val _here = MutableStateFlow<HereContext?>(null)
    val here = _here.asStateFlow()

    private val _expenses = MutableStateFlow<ExpensePage?>(null)
    val expenses = _expenses.asStateFlow()
    private val _checklists = MutableStateFlow<List<Checklist>>(emptyList())
    val checklists = _checklists.asStateFlow()
    private val _calendars = MutableStateFlow<List<CalendarListEntry>>(emptyList())
    val calendars = _calendars.asStateFlow()
    private val _settingsFailure = MutableStateFlow<ApiFailure?>(null)
    val settingsFailure = _settingsFailure.asStateFlow()

    private val sharePrefs = app.getSharedPreferences("journey_share", Context.MODE_PRIVATE)
    private val _sharing = MutableStateFlow(sharePrefs.getBoolean("on", false))
    val sharing = _sharing.asStateFlow()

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
        viewModelScope.launch {
            selectedTrip.map { it?.id }.distinctUntilChanged().collect { id ->
                if (foreground && id != null) container.realtime.acquire(FOREGROUND_HOLDER, id)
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
            val failure = ApiFailure.from(e)
            _syncFailure.value = failure
            if (failure == ApiFailure.Unauthorized) auth.signOut()
        } finally {
            _syncing.value = false
        }
    }

    fun selectTrip(tripId: String) = viewModelScope.launch { repo.selectTrip(tripId) }

    fun loadGallery(scope: GalleryScope, axis: GalleryAxis, filter: GalleryFilter) = viewModelScope.launch {
        val tripId = if (scope == GalleryScope.CURRENT) selectedTrip.value?.id else null
        _gallery.value = try {
            repo.refreshGallery(
                tripId = tripId,
                scene = if (axis == GalleryAxis.BY_THEME) filter.scene else null,
                q = if (axis == GalleryAxis.BY_THEME) filter.query else null,
                favorite = if (axis == GalleryAxis.BEST && filter.favoriteOnly) true else null,
                collapseBursts = if (axis == GalleryAxis.BEST) true else null,
            )
        } catch (e: Exception) {
            cachedGallery.value.filter { tripId == null || it.item.tripId == tripId }
        }
    }

    fun loadHere(lat: Double, lng: Double) = viewModelScope.launch {
        val tripId = selectedTrip.value?.id ?: return@launch
        _here.value = runCatching { container.api.getHereContext(tripId, lat, lng) }.getOrNull()
    }

    fun loadSettings() = viewModelScope.launch {
        val tripId = selectedTrip.value?.id
        try {
            if (tripId != null) {
                _expenses.value = container.api.listExpenses(tripId)
                _checklists.value = container.api.listChecklists(tripId).items
            }
            if (me.value?.calendarConnection != null) {
                _calendars.value = container.api.listGoogleCalendars().items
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

    fun setSharing(on: Boolean) {
        val trip = selectedTrip.value
        sharePrefs.edit().putBoolean("on", on).apply()
        _sharing.value = on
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

    /** 위치 공유·실시간 연결을 끊고 토큰과 기기에 저장한 여정 자료를 지운 뒤 지오펜스·출발 확인을 거둔다. */
    fun signOut() {
        setSharing(false)
        container.realtime.release(FOREGROUND_HOLDER)
        auth.signOut()
        viewModelScope.launch {
            repo.clearLocal()
            LocationGuide(getApplication()).sync()
        }
    }

    companion object {
        private const val FOREGROUND_HOLDER = "foreground"

        fun isOnline(context: Context): Boolean {
            val cm = context.getSystemService(ConnectivityManager::class.java)
            val caps = cm.getNetworkCapabilities(cm.activeNetwork) ?: return false
            return caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
        }
    }
}
