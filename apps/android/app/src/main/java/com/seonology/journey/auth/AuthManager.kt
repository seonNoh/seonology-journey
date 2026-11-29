package com.seonology.journey.auth

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.util.Log
import androidx.browser.customtabs.CustomTabsIntent
import com.seonology.journey.BuildConfig
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.suspendCancellableCoroutine
import net.openid.appauth.AppAuthConfiguration
import net.openid.appauth.AuthState
import net.openid.appauth.AuthorizationException
import net.openid.appauth.AuthorizationRequest
import net.openid.appauth.AuthorizationResponse
import net.openid.appauth.AuthorizationService
import net.openid.appauth.AuthorizationServiceConfiguration
import net.openid.appauth.CodeVerifierUtil
import net.openid.appauth.ResponseTypeValues
import net.openid.appauth.connectivity.ConnectionBuilder
import net.openid.appauth.connectivity.DefaultConnectionBuilder
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/** 로그인 방식. 인증서 로그인은 Keycloak 에 x509-idp 브로커를 바로 고르게 한다. */
enum class LoginMethod { CERTIFICATE, PASSWORD }

class AuthRequiredException : Exception("로그인이 필요하다")

/**
 * AppAuth Custom Tabs 로그인(설계서 4장).
 * 클라이언트 `journey-android`, PKCE S256, Redirect URI 는 App Links 로 받는
 * https://journey.seonology.com/auth/mobile-callback 이다.
 */
class AuthManager(private val context: Context, private val store: AuthStateStore) {
    private val issuer: Uri = Uri.parse(BuildConfig.OIDC_ISSUER)

    // 운영 issuer 는 https 이다. 에뮬레이터 검증용 목 서버(http)를 가리킬 때만 http 연결을 허용한다.
    private val insecureIssuer = BuildConfig.DEBUG && issuer.scheme == "http"

    private val appAuthConfig: AppAuthConfiguration = AppAuthConfiguration.Builder()
        .setConnectionBuilder(if (insecureIssuer) PlainHttpConnectionBuilder else DefaultConnectionBuilder.INSTANCE)
        .setSkipIssuerHttpsCheck(insecureIssuer)
        .build()

    private val service: AuthorizationService by lazy { AuthorizationService(context, appAuthConfig) }

    private var state: AuthState = store.read() ?: AuthState()
    private val _signedIn = MutableStateFlow(state.isAuthorized)
    val signedIn: StateFlow<Boolean> = _signedIn.asStateFlow()

    private suspend fun discover(): AuthorizationServiceConfiguration =
        state.authorizationServiceConfiguration ?: suspendCancellableCoroutine { cont ->
            AuthorizationServiceConfiguration.fetchFromIssuer(
                issuer,
                { config, ex ->
                    if (config != null) cont.resume(config) else cont.resumeWithException(ex ?: IllegalStateException())
                },
                appAuthConfig.connectionBuilder,
            )
        }

    /** 로그인 요청을 만들고 Custom Tabs 로 여는 Intent 를 돌려준다. */
    suspend fun loginIntent(method: LoginMethod): Intent {
        val config = discover()
        val builder = AuthorizationRequest.Builder(
            config,
            BuildConfig.OIDC_CLIENT_ID,
            ResponseTypeValues.CODE,
            Uri.parse(BuildConfig.OIDC_REDIRECT_URI),
        )
            .setScopes("openid")
            // AppAuth 는 기기가 SHA-256 을 지원하면 S256 챌린지를 만든다.
            .setCodeVerifier(CodeVerifierUtil.generateRandomCodeVerifier())
        if (method == LoginMethod.CERTIFICATE) {
            builder.setAdditionalParameters(mapOf("kc_idp_hint" to BuildConfig.CERT_IDP_HINT))
        }
        val request = builder.build()
        check(request.codeVerifierChallengeMethod == "S256") { "PKCE S256 을 만들 수 없다" }
        // 디버그 빌드가 로컬 목 서버(http)를 쓸 때만: 브라우저 없이 인가 요청을 재현하도록 주소를 남긴다.
        if (insecureIssuer) Log.d("JourneyAuth", "authorize ${request.toUri()}")
        val tabs = service.createCustomTabsIntentBuilder(request.toUri()).build()
        return service.getAuthorizationRequestIntent(request, tabs)
    }

    /** Custom Tabs 결과를 받아 토큰을 교환하고 암호화 저장소에 보관한다. */
    suspend fun completeLogin(data: Intent?) {
        val intent = data ?: throw AuthorizationException.GeneralErrors.USER_CANCELED_AUTH_FLOW
        val response = AuthorizationResponse.fromIntent(intent)
        val error = AuthorizationException.fromIntent(intent)
        val next = AuthState(response, error)
        if (response == null) throw error ?: AuthorizationException.GeneralErrors.USER_CANCELED_AUTH_FLOW
        val tokens = suspendCancellableCoroutine { cont ->
            service.performTokenRequest(response.createTokenExchangeRequest()) { tokenResponse, ex ->
                if (tokenResponse != null) cont.resume(tokenResponse) else cont.resumeWithException(ex!!)
            }
        }
        next.update(tokens, null)
        state = next
        store.write(next)
        _signedIn.value = next.isAuthorized
    }

    /** 만료가 가까우면 Refresh Token 으로 갱신한 Access Token 을 돌려준다. */
    suspend fun freshAccessToken(): String {
        if (!state.isAuthorized) throw AuthRequiredException()
        return suspendCancellableCoroutine { cont ->
            state.performActionWithFreshTokens(service) { accessToken, _, ex ->
                if (accessToken != null) {
                    store.write(state)
                    cont.resume(accessToken)
                } else {
                    if (ex?.type == AuthorizationException.TYPE_OAUTH_TOKEN_ERROR) signOut()
                    cont.resumeWithException(ex ?: AuthRequiredException())
                }
            }
        }
    }

    fun signOut() {
        state = AuthState()
        store.clear()
        _signedIn.value = false
    }

    fun dispose() = service.dispose()

    /** 디버그 빌드에서 http 목 issuer 에 붙을 때만 쓴다. */
    private object PlainHttpConnectionBuilder : ConnectionBuilder {
        override fun openConnection(uri: Uri): HttpURLConnection =
            (URL(uri.toString()).openConnection() as HttpURLConnection).apply {
                connectTimeout = TimeUnit.SECONDS.toMillis(15).toInt()
                readTimeout = TimeUnit.SECONDS.toMillis(10).toInt()
                instanceFollowRedirects = false
            }
    }

    companion object {
        /** Custom Tabs 를 띄울 때 쓰는 공통 빌더. 설정 화면의 웹 연동 페이지에도 쓴다. */
        fun openInCustomTab(context: Context, url: String) {
            CustomTabsIntent.Builder().build().launchUrl(context, Uri.parse(url))
        }
    }
}
