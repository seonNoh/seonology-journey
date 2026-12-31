package com.seonology.journey.core.auth

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.util.Log
import androidx.core.net.toUri
import com.seonology.journey.core.network.TokenSource
import dagger.Binds
import dagger.Module
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import net.openid.appauth.AppAuthConfiguration
import net.openid.appauth.AuthState
import net.openid.appauth.AuthorizationException
import net.openid.appauth.AuthorizationRequest
import net.openid.appauth.AuthorizationResponse
import net.openid.appauth.AuthorizationService
import net.openid.appauth.AuthorizationServiceConfiguration
import net.openid.appauth.CodeVerifierUtil
import net.openid.appauth.ResponseTypeValues
import net.openid.appauth.TokenRequest
import net.openid.appauth.TokenResponse
import net.openid.appauth.connectivity.ConnectionBuilder
import net.openid.appauth.connectivity.DefaultConnectionBuilder
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/** `:app`이 `BuildConfig`의 값으로 제공한다. */
data class AuthConfig(
    val issuer: String,
    val clientId: String,
    val redirectUri: String,
    val certificateIdpHint: String,
    /** 에뮬레이터에서 가짜 서버(http)를 쓸 때만 켠다. `BuildConfig.DEBUG`를 넣는다. */
    val allowHttp: Boolean = false,
)

/** 로그인 방식. 인증서 로그인은 Keycloak이 인증서 화면을 바로 열게 한다. */
enum class LoginMethod { CERTIFICATE, PASSWORD }

enum class AuthStatus {
    /** 로그인한 적이 없거나 사용자가 로그아웃함 */
    SignedOut,
    SignedIn,

    /** 갱신할 수 없음. 저장된 자료와 전송 대기열은 그대로 있으며 화면에 「다시 로그인」 카드를 보여 준다. */
    ReauthRequired,
}

/**
 * 로그인과 토큰 갱신. 클라이언트는 `journey-android`, PKCE S256이며 결과는 App Links로 받는다.
 *
 * 서버가 갱신 토큰을 매번 교체하고 이전 것은 한 번도 다시 받지 않으므로, 갱신과 저장을 잠금 하나로 묶는다.
 * 이 클래스는 휴대폰의 자료를 지우지 않는다. 자료는 사용자가 로그아웃할 때 [SessionTerminator]만 지운다.
 */
@Singleton
class AuthManager @Inject constructor(
    @ApplicationContext private val context: Context,
    private val store: AuthStateStore,
    private val config: AuthConfig,
) : TokenSource {
    private val lock = Mutex()
    private val issuer: Uri = config.issuer.toUri()
    private val plainHttp = config.allowHttp && issuer.scheme == "http"

    private val appAuth: AppAuthConfiguration = AppAuthConfiguration.Builder()
        .setConnectionBuilder(if (plainHttp) PlainHttpConnectionBuilder else DefaultConnectionBuilder.INSTANCE)
        .setSkipIssuerHttpsCheck(plainHttp)
        .build()
    private val service by lazy { AuthorizationService(context, appAuth) }

    private var state: AuthState = store.read() ?: AuthState()
    private val _status = MutableStateFlow(
        when {
            state.isAuthorized -> AuthStatus.SignedIn
            store.exists -> AuthStatus.ReauthRequired
            else -> AuthStatus.SignedOut
        },
    )
    val status: StateFlow<AuthStatus> = _status.asStateFlow()

    /** 로그인 화면을 여는 Intent */
    suspend fun loginIntent(method: LoginMethod): Intent {
        val request = AuthorizationRequest.Builder(discover(), config.clientId, ResponseTypeValues.CODE, config.redirectUri.toUri())
            .setScopes(SCOPES)
            .setCodeVerifier(CodeVerifierUtil.generateRandomCodeVerifier())
            .apply { if (method == LoginMethod.CERTIFICATE) setAdditionalParameters(mapOf("kc_idp_hint" to config.certificateIdpHint)) }
            .build()
        check(request.codeVerifierChallengeMethod == "S256") { "PKCE S256을 만들 수 없음" }
        // 가짜 서버를 쓸 때만: 브라우저 없이 인가 요청을 재현하도록 주소를 남긴다.
        if (plainHttp) Log.d("JourneyAuth", "authorize ${request.toUri()}")
        return service.getAuthorizationRequestIntent(request, service.createCustomTabsIntentBuilder(request.toUri()).build())
    }

    /**
     * 로그인 결과를 토큰으로 바꿔 저장한다. 사용자가 닫았거나 실패하면 [AuthorizationException]을 던지고 이전 상태를 유지한다.
     *
     * @param clearPrevious 앞서 로그인했던 사람과 다른 사람이면, 새 토큰을 쓰기 시작하기 전에 부른다. 여기서 앞사람의 자료를 지운다.
     * 새 토큰을 먼저 쓰면 대기 중이던 앞사람의 변경이 이 사람의 이름으로 전송될 수 있다. 실패하면 로그인하지 않는다.
     * @return 앞서 로그인했던 사람과 다른 사람이면 true
     */
    suspend fun completeLogin(data: Intent?, clearPrevious: suspend () -> Unit = {}): Boolean {
        val response = data?.let(AuthorizationResponse::fromIntent)
            ?: throw data?.let(AuthorizationException::fromIntent) ?: AuthorizationException.GeneralErrors.USER_CANCELED_AUTH_FLOW
        return withContext(NonCancellable) {
            val next = AuthState(response, null)
            next.update(exchange(response.createTokenExchangeRequest()), null)
            val before = lock.withLock { state.subject }
            val other = before != null && before != next.subject
            // 동기화가 끝나기를 기다리는 동안 그 동기화가 토큰을 요청할 수 있으므로 잠금 밖에서 부른다.
            if (other) clearPrevious()
            lock.withLock {
                state = next
                store.write(next)
                _status.value = AuthStatus.SignedIn
            }
            other
        }
    }

    override suspend fun current(): String? = lock.withLock {
        when {
            !state.isAuthorized -> null
            state.needsTokenRefresh -> renew()
            else -> state.accessToken
        }
    }

    override suspend fun refresh(rejected: String?): String? = lock.withLock {
        when {
            !state.isAuthorized -> null
            // 잠금을 기다리는 동안 다른 요청이 이미 새로 받았다.
            state.accessToken != rejected && !state.needsTokenRefresh -> state.accessToken
            else -> renew()
        }
    }

    /** 새 토큰도 거절됐다. 서버의 일시적인 문제일 수 있으므로 토큰은 남겨 두고, 다음 갱신에 성공하면 저절로 풀린다. */
    override suspend fun rejected(token: String) = lock.withLock {
        if (state.accessToken == token) _status.value = AuthStatus.ReauthRequired
    }

    /** 토큰을 지운다. [SessionTerminator]만 부른다. */
    internal suspend fun signOut() = lock.withLock {
        state = AuthState()
        store.clear()
        _status.value = AuthStatus.SignedOut
    }

    /**
     * 갱신 토큰을 한 번 쓰고 새 토큰을 저장한 뒤에 돌려준다. [lock]을 쥔 채로 부른다.
     * 부른 쪽이 취소돼도 끝까지 실행한다. 중간에 그만두면 이미 폐기된 갱신 토큰만 남는다.
     */
    private suspend fun renew(): String? = withContext(NonCancellable) {
        if (state.refreshToken == null) {
            _status.value = AuthStatus.ReauthRequired
            return@withContext null
        }
        try {
            state.update(exchange(state.createTokenRefreshRequest()), null)
            store.write(state)
            _status.value = AuthStatus.SignedIn
            state.accessToken
        } catch (e: AuthorizationException) {
            // 연결 오류와 인증 서버의 일시적인 오류는 로그인 만료가 아니다. 다음에 다시 시도한다.
            if (e.type != AuthorizationException.TYPE_OAUTH_TOKEN_ERROR || e == AuthorizationException.TokenRequestErrors.OTHER) {
                throw IOException("토큰을 갱신하지 못함: ${e.error ?: e.code}", e)
            }
            state.update(null as TokenResponse?, e)
            store.write(state)
            _status.value = AuthStatus.ReauthRequired
            null
        }
    }

    private suspend fun discover(): AuthorizationServiceConfiguration =
        state.authorizationServiceConfiguration ?: suspendCancellableCoroutine { waiting ->
            AuthorizationServiceConfiguration.fetchFromIssuer(
                issuer,
                { found, error ->
                    if (found != null) waiting.resume(found) else waiting.resumeWithException(error ?: AuthorizationException.GeneralErrors.NETWORK_ERROR)
                },
                appAuth.connectionBuilder,
            )
        }

    /** 결과는 메인 스레드로 온다. 메인 스레드를 막은 채로 기다리면 안 된다. */
    private suspend fun exchange(request: TokenRequest): TokenResponse = suspendCancellableCoroutine { waiting ->
        service.performTokenRequest(request) { response, error ->
            if (response != null) waiting.resume(response) else waiting.resumeWithException(error ?: AuthorizationException.GeneralErrors.NETWORK_ERROR)
        }
    }

    private val AuthState.subject: String? get() = runCatching { parsedIdToken?.subject }.getOrNull()

    private object PlainHttpConnectionBuilder : ConnectionBuilder {
        override fun openConnection(uri: Uri): HttpURLConnection = (URL(uri.toString()).openConnection() as HttpURLConnection).apply {
            connectTimeout = TimeUnit.SECONDS.toMillis(15).toInt()
            readTimeout = TimeUnit.SECONDS.toMillis(10).toInt()
            instanceFollowRedirects = false
        }
    }

    internal companion object {
        /** `offline_access`가 있어야 밤사이 사진을 올리는 동안 로그인이 유지된다. 1.15.1에서 로그인한 사람은 다시 로그인할 때 적용된다. */
        val SCOPES = listOf("openid", "profile", "email", "offline_access")
    }
}

@Module
@InstallIn(SingletonComponent::class)
abstract class AuthModule {
    @Binds
    abstract fun tokens(manager: AuthManager): TokenSource
}

/** 사용자가 로그인 화면을 닫았는지. 오류 문구를 보여 주지 않는다. */
val Throwable.isLoginCanceled: Boolean
    get() = this == AuthorizationException.GeneralErrors.USER_CANCELED_AUTH_FLOW || this == AuthorizationException.GeneralErrors.PROGRAM_CANCELED_AUTH_FLOW
