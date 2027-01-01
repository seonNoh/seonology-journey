package com.seonology.journey

import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.auth.AuthManager
import com.seonology.journey.core.auth.AuthStatus
import com.seonology.journey.core.auth.LoginMethod
import com.seonology.journey.core.auth.isLoginCanceled
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.UserSettingsDao
import com.seonology.journey.core.location.LocationShare
import com.seonology.journey.core.media.ShareMediaHelper
import com.seonology.journey.core.media.ShareResult
import com.seonology.journey.core.sync.PlacesAvailability
import com.seonology.journey.feature.settings.UserPreferences
import com.seonology.journey.feature.trips.Connection
import com.seonology.journey.feature.trips.TripSelection
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject

enum class LoginProblem { NO_BROWSER, CONNECT_FAILED, NOT_FINISHED }

data class LoginState(val busy: Boolean = false, val problem: LoginProblem? = null)

/** 화면 위쪽에 표시할 상태. [waiting]은 전송을 기다리는 변경, [problems]는 확인이 필요한 변경의 수이다. */
data class AppNotice(val online: Boolean = true, val reauth: Boolean = false, val waiting: Int = 0, val problems: Int = 0)

@HiltViewModel
class AppViewModel @Inject constructor(
    private val auth: AuthManager,
    private val steps: SessionStepsImpl,
    private val selection: TripSelection,
    private val share: ShareMediaHelper,
    private val preferences: UserPreferences,
    val locationShare: LocationShare,
    settings: UserSettingsDao,
    outbox: OutboxDao,
    connection: Connection,
    availability: PlacesAvailability,
) : ViewModel() {
    val status: StateFlow<AuthStatus> = auth.status

    /** 내 식별자. 설정의 번호가 계정의 식별자(`user_settings.user_sub`)와 같아 인터넷이 없어도 알 수 있다. */
    val me: StateFlow<String?> = settings.observe().map { it?.id }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    /** 서버에 장소 기능이 있는지. 없으면 장소의 메뉴와 버튼을 숨긴다. */
    val places: StateFlow<Boolean> = availability.available

    private val _login = MutableStateFlow(LoginState())
    val login: StateFlow<LoginState> = _login.asStateFlow()

    val notice: StateFlow<AppNotice> = combine(
        connection.online, auth.status, outbox.observeWaiting(), outbox.observeProblems().map { it.size },
    ) { online, status, waiting, problems -> AppNotice(online, status == AuthStatus.ReauthRequired, waiting, problems) }
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), AppNotice())

    private val _added = Channel<ShareResult>(4, BufferOverflow.DROP_OLDEST)

    /** 기록 버튼의 「사진 올리기」로 대기열에 넣은 결과 */
    val added = _added.receiveAsFlow()

    /** 로그인 화면을 여는 Intent. 열 수 없으면 이유를 남기고 null을 돌려준다. */
    suspend fun loginIntent(method: LoginMethod): Intent? {
        _login.value = LoginState(busy = true)
        return try {
            auth.loginIntent(method)
        } catch (e: CancellationException) {
            _login.value = LoginState()
            throw e
        } catch (_: ActivityNotFoundException) {
            loginFailed(LoginProblem.NO_BROWSER)
        } catch (_: Exception) {
            loginFailed(LoginProblem.CONNECT_FAILED)
        }
    }

    fun loginFailed(problem: LoginProblem): Intent? {
        _login.value = LoginState(problem = problem)
        return null
    }

    fun completeLogin(data: Intent?) {
        viewModelScope.launch {
            _login.update { it.copy(busy = true) }
            val problem = try {
                auth.completeLogin(data, steps::clearForOtherPerson)
                null
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                LoginProblem.NOT_FINISHED.takeUnless { e.isLoginCanceled }
            }
            _login.value = LoginState(problem = problem)
        }
    }

    /** 보고 있는 여행. 없으면 진행 중이거나 가장 가까운 여행 */
    suspend fun activeTrip(): String? = selection.active.first()?.id

    fun setHideAmounts(hide: Boolean) {
        viewModelScope.launch { preferences.setHideAmounts(hide) }
    }

    fun addMedia(uris: List<Uri>, tripId: String?) {
        if (uris.isEmpty()) return // 고르지 않고 닫음
        viewModelScope.launch { _added.send(share.receive(uris, tripId ?: activeTrip())) }
    }
}
