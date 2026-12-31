package com.seonology.journey.core.auth

import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageInfo
import android.content.pm.Signature
import android.net.Uri
import android.os.Looper
import android.util.Base64
import com.google.crypto.tink.Aead
import com.google.crypto.tink.KeyTemplates
import com.google.crypto.tink.RegistryConfiguration
import com.google.crypto.tink.aead.AeadConfig
import com.google.crypto.tink.integration.android.AndroidKeysetManager
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.NetworkModule
import kotlinx.coroutines.runBlocking
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import mockwebserver3.SocketEffect
import net.openid.appauth.AuthState
import net.openid.appauth.AuthorizationException
import net.openid.appauth.AuthorizationRequest
import net.openid.appauth.AuthorizationResponse
import net.openid.appauth.AuthorizationServiceConfiguration
import net.openid.appauth.TokenResponse
import okhttp3.Request
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import java.io.File
import java.io.IOException
import java.util.concurrent.Callable
import java.util.concurrent.CountDownLatch
import java.util.concurrent.ExecutionException
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

/** 인증 서버는 운영 Keycloak처럼 갱신 토큰을 매번 교체하고, 한 번 쓴 갱신 토큰을 거절한다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class AuthManagerTest {
    private val context: Context = RuntimeEnvironment.getApplication()
    private val server = MockWebServer()
    private val pool = Executors.newFixedThreadPool(8)

    private val refreshes = AtomicInteger()
    private var generation = 0
    private var tokenReply: (() -> MockResponse)? = null
    private var firstWave = CountDownLatch(0)
    private var apiAccepts: (String?) -> Boolean = { it == "Bearer access-$generation" }

    @Before
    fun start() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse = when (request.url.encodedPath) {
                "/realm/.well-known/openid-configuration" -> json(200, discovery())
                "/realm/token" -> token(request)
                else -> {
                    val ok = apiAccepts(request.headers["Authorization"])
                    if (!ok) { // 거절되는 첫 요청이 모두 도착한 뒤에 함께 401을 돌려준다.
                        firstWave.countDown()
                        firstWave.await(10, TimeUnit.SECONDS)
                    }
                    MockResponse(code = if (ok) 200 else 401)
                }
            }
        }
        server.start()
    }

    @After
    fun stop() {
        pool.shutdownNow()
        server.close()
    }

    private fun json(code: Int, body: String) = MockResponse.Builder().code(code).setHeader("Content-Type", "application/json").body(body).build()

    @Synchronized
    private fun token(request: RecordedRequest): MockResponse {
        tokenReply?.let { return it() }
        val form = Uri.parse("x://x?" + request.body!!.utf8())
        if (form.getQueryParameter("grant_type") == "authorization_code") {
            generation = 1
            return json(200, tokens(idToken(form.getQueryParameter("code")!!)))
        }
        refreshes.incrementAndGet()
        if (form.getQueryParameter("refresh_token") != "refresh-$generation") return json(400, INVALID_GRANT)
        generation++
        return json(200, tokens(null))
    }

    private fun tokens(idToken: String?) =
        """{"access_token":"access-$generation","refresh_token":"refresh-$generation","token_type":"Bearer","expires_in":300${idToken?.let { ""","id_token":"$it"""" }.orEmpty()}}"""

    private fun idToken(codeAndNonce: String): String {
        val (sub, nonce) = codeAndNonce.split("|")
        val now = System.currentTimeMillis() / 1000
        fun part(text: String) = Base64.encodeToString(text.toByteArray(), Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING)
        return part("""{"alg":"none"}""") + "." +
            part("""{"iss":"${server.url("/realm")}","sub":"$sub","aud":"journey-android","exp":${now + 300},"iat":$now,"nonce":"$nonce"}""") + ".x"
    }

    private fun discovery(): String {
        val realm = server.url("/realm")
        return """{"issuer":"$realm","authorization_endpoint":"$realm/auth","token_endpoint":"$realm/token","jwks_uri":"$realm/certs",
            "response_types_supported":["code"],"subject_types_supported":["public"],"id_token_signing_alg_values_supported":["RS256"]}"""
    }

    private val service get() = AuthorizationServiceConfiguration(Uri.parse("${server.url("/realm/auth")}"), Uri.parse("${server.url("/realm/token")}"))

    private fun authorization(sub: String): AuthorizationResponse {
        val request = AuthorizationRequest.Builder(service, "journey-android", "code", Uri.parse(REDIRECT)).build()
        return AuthorizationResponse.Builder(request).setState(request.state).setAuthorizationCode("$sub|${request.nonce}").build()
    }

    /** 로그인된 상태로 앱을 연다. 접근 토큰은 `access-0`, 갱신 토큰은 `refresh-0`이다. */
    private fun signedIn(expiresIn: Long = 300_000): AuthState {
        val login = authorization("me")
        val tokens = TokenResponse.Builder(login.createTokenExchangeRequest()).setAccessToken("access-0").setRefreshToken("refresh-0")
            .setAccessTokenExpirationTime(System.currentTimeMillis() + expiresIn).setTokenType("Bearer").build()
        return AuthState(login, tokens, null)
    }

    private fun manager() = AuthManager(
        context, AuthStateStore(context),
        AuthConfig(server.url("/realm").toString(), "journey-android", REDIRECT, "x509-idp", allowHttp = true),
    )

    private fun signedInManager(expiresIn: Long = 300_000): AuthManager {
        AuthStateStore(context).write(signedIn(expiresIn))
        return manager()
    }

    /** 다른 스레드에서 실행하고, 그동안 AppAuth의 결과가 오는 메인 스레드를 돌린다. */
    private fun <T> all(tasks: List<() -> T>): List<T> {
        val running = tasks.map { pool.submit(Callable { it() }) }
        val limit = System.nanoTime() + TimeUnit.SECONDS.toNanos(30)
        while (running.any { !it.isDone }) {
            check(System.nanoTime() < limit) { "30초 안에 끝나지 않음" }
            shadowOf(Looper.getMainLooper()).idle()
            Thread.sleep(5)
        }
        return running.map { try { it.get() } catch (e: ExecutionException) { throw e.cause!! } }
    }

    private fun <T> run(block: suspend () -> T): T = all(listOf { runBlocking { block() } }).single()

    @Test
    fun `함께 401을 받은 요청 5개는 토큰을 한 번만 갱신하고 모두 다시 보낸다`() {
        val auth = signedInManager()
        generation = 0
        apiAccepts = { it == "Bearer access-1" } // 서버는 access-0을 더 받지 않는다
        firstWave = CountDownLatch(5)
        val client = NetworkModule.client(auth, ApiBase(server.url("/api/v1/").toString()))
        val request = Request.Builder().url(server.url("/api/v1/trips")).build()

        val codes = all(List(5) { { client.newCall(request).execute().use { it.code } } })

        assertEquals(List(5) { 200 }, codes)
        assertEquals(1, refreshes.get())
        val saved = AuthStateStore(context).read()!!
        assertEquals("refresh-1", saved.refreshToken)
        assertEquals("access-1", saved.accessToken)
        assertEquals(AuthStatus.SignedIn, auth.status.value)
        assertEquals(10, List(server.requestCount) { server.takeRequest() }.count { it.url.encodedPath == "/api/v1/trips" })
    }

    @Test
    fun `갱신할 때마다 바뀐 갱신 토큰을 저장하므로 앱을 다시 열어도 이어진다`() {
        val auth = signedInManager(expiresIn = 0)
        assertEquals("access-1", run { auth.current() })
        assertEquals("access-2", run { auth.refresh("access-1") })
        assertEquals("access-2", run { auth.refresh("access-1") }) // 이미 바뀐 토큰이므로 갱신하지 않는다
        assertEquals("access-3", run { manager().refresh("access-2") })
        assertEquals(3, refreshes.get())
    }

    @Test
    fun `갱신이 거부되면 자료를 두고 다시 로그인을 요청한다`() {
        val database = context.getDatabasePath("journey-v2.db").apply { parentFile!!.mkdirs(); writeText("자료") }
        val upload = File(context.filesDir, "uploads/a.jpg").apply { parentFile!!.mkdirs(); writeText("사진") }
        val auth = signedInManager(expiresIn = 0)
        tokenReply = { json(400, INVALID_GRANT) }

        assertNull(run { auth.current() })

        assertEquals(AuthStatus.ReauthRequired, auth.status.value)
        assertEquals("자료", database.readText())
        assertEquals("사진", upload.readText())
        assertNull(run { auth.current() }) // 폐기된 토큰으로 다시 시도하지 않는다
        assertEquals(1, server.requestCount)
        assertEquals(AuthStatus.ReauthRequired, manager().status.value) // 앱을 다시 열어도 같다
    }

    @Test
    fun `연결이 끊겨 갱신하지 못하면 로그인을 유지하고 다음에 다시 갱신한다`() {
        val auth = signedInManager(expiresIn = 0)
        tokenReply = { MockResponse.Builder().onRequestStart(SocketEffect.ShutdownConnection).build() }
        assertThrows(IOException::class.java) { run { auth.current() } }
        assertEquals(AuthStatus.SignedIn, auth.status.value)
        assertEquals("refresh-0", AuthStateStore(context).read()!!.refreshToken)

        tokenReply = null
        assertEquals("access-1", run { auth.current() })
    }

    @Test
    fun `인증 서버의 일시적인 오류도 로그인 만료로 보지 않는다`() {
        val auth = signedInManager(expiresIn = 0)
        for (reply in listOf(json(500, """{"error":"unknown_error"}"""), MockResponse(code = 503, body = "<html>unavailable</html>"))) {
            tokenReply = { reply }
            assertThrows(IOException::class.java) { run { auth.current() } }
            assertEquals(AuthStatus.SignedIn, auth.status.value)
        }
    }

    @Test
    fun `새 토큰도 거절되면 다시 로그인을 요청하고 갱신에 성공하면 풀린다`() {
        val auth = signedInManager()
        apiAccepts = { false }
        val client = NetworkModule.client(auth, ApiBase(server.url("/api/v1/").toString()))
        assertEquals(401, run { client.newCall(Request.Builder().url(server.url("/api/v1/me")).build()).execute().use { it.code } })
        assertEquals(AuthStatus.ReauthRequired, auth.status.value)
        assertEquals("access-2", run { auth.refresh("access-1") })
        assertEquals(AuthStatus.SignedIn, auth.status.value)
    }

    @Test
    fun `1_15_1이 저장한 로그인을 그대로 읽는다`() {
        // 1.15.1의 AuthStateStore와 같은 이름과 방식으로 저장한다. 이름은 상수를 쓰지 않고 직접 적는다.
        AeadConfig.register()
        val aead = AndroidKeysetManager.Builder().withSharedPref(context, "auth_state_keyset", "journey_auth_keyset")
            .withKeyTemplate(KeyTemplates.get("AES256_GCM")).withMasterKeyUri("android-keystore://journey_auth_master_key").build()
            .keysetHandle.getPrimitive(RegistryConfiguration.get(), Aead::class.java)
        val cipher = aead.encrypt(signedIn().jsonSerializeString().toByteArray(), "journey-android-auth-state".toByteArray())
        context.getSharedPreferences("journey_auth", Context.MODE_PRIVATE).edit()
            .putString("auth_state", Base64.encodeToString(cipher, Base64.NO_WRAP)).commit()

        val auth = manager()
        assertEquals(AuthStatus.SignedIn, auth.status.value)
        assertEquals("access-0", run { auth.current() })
    }

    @Test
    fun `저장된 로그인을 읽지 못하면 로그아웃이 아니라 다시 로그인을 요청한다`() {
        context.getSharedPreferences("journey_auth", Context.MODE_PRIVATE).edit().putString("auth_state", "AAAA").commit()
        assertEquals(AuthStatus.ReauthRequired, manager().status.value)
        context.getSharedPreferences("journey_auth", Context.MODE_PRIVATE).edit().clear().commit()
        assertEquals(AuthStatus.SignedOut, manager().status.value)
    }

    private fun installBrowser() {
        val component = ComponentName("browser", "browser.Main")
        val packages = shadowOf(context.packageManager)
        @Suppress("DEPRECATION") // AppAuth 0.11.1이 이 칸으로 브라우저를 구분한다
        packages.installPackage(PackageInfo().apply { packageName = "browser"; signatures = arrayOf(Signature("00")) })
        packages.addActivityIfNotPresent(component)
        packages.addIntentFilterForActivity(
            component,
            IntentFilter(Intent.ACTION_VIEW).apply {
                addCategory(Intent.CATEGORY_BROWSABLE)
                addDataScheme("http")
                addDataScheme("https")
            },
        )
    }

    @Test
    fun `로그인 요청은 offline_access와 PKCE S256을 쓰고 인증서 로그인만 힌트를 넣는다`() {
        installBrowser()
        val auth = manager()
        fun request(method: LoginMethod): AuthorizationRequest {
            val intent = run { auth.loginIntent(method) }
            return AuthorizationRequest.jsonDeserialize(intent.getStringExtra("authRequest")!!)
        }
        val certificate = request(LoginMethod.CERTIFICATE)
        assertEquals(setOf("openid", "profile", "email", "offline_access"), certificate.scopeSet)
        assertEquals("S256", certificate.codeVerifierChallengeMethod)
        assertEquals("x509-idp", certificate.additionalParameters["kc_idp_hint"])
        assertEquals(REDIRECT, certificate.redirectUri.toString())
        assertNull(request(LoginMethod.PASSWORD).additionalParameters["kc_idp_hint"])
    }

    @Test
    fun `로그인하면 토큰을 저장하고 다른 사람이면 알려 준다`() {
        val auth = manager()
        assertFalse(run { auth.completeLogin(authorization("me").toIntent()) })
        assertEquals(AuthStatus.SignedIn, auth.status.value)
        assertEquals("refresh-1", AuthStateStore(context).read()!!.refreshToken)
        assertFalse(run { auth.completeLogin(authorization("me").toIntent()) })
        assertTrue(run { auth.completeLogin(authorization("partner").toIntent()) })
        assertThrows(AuthorizationException::class.java) { run { auth.completeLogin(null) } }
        assertEquals(AuthStatus.SignedIn, auth.status.value)
    }

    @Test
    fun `다른 사람이 로그인하면 새 토큰을 쓰기 전에 앞사람의 자료를 지운다`() {
        fun savedSubject() = AuthStateStore(context).read()!!.parsedIdToken!!.subject
        val auth = manager()
        val cleared = mutableListOf<String>()
        val clear: suspend () -> Unit = {
            assertEquals("access-1", auth.current()) // 지우는 동안 끝나지 않은 동기화가 토큰을 요청해도 멈추지 않는다
            cleared += savedSubject()
        }
        run { auth.completeLogin(authorization("me").toIntent(), clear) }
        run { auth.completeLogin(authorization("me").toIntent(), clear) }
        assertEquals(emptyList<String>(), cleared)
        run { auth.completeLogin(authorization("partner").toIntent(), clear) }
        assertEquals(listOf("me"), cleared)
        assertEquals("partner", savedSubject())
    }

    @Test
    fun `앞사람의 자료를 지우지 못하면 로그인하지 않는다`() {
        val auth = manager()
        run { auth.completeLogin(authorization("me").toIntent()) }
        assertThrows(IllegalStateException::class.java) {
            run { auth.completeLogin(authorization("partner").toIntent()) { error("지우지 못함") } }
        }
        assertEquals("me", AuthStateStore(context).read()!!.parsedIdToken!!.subject)
    }

    @Test
    fun `로그아웃하면 토큰만 지운다`() {
        val auth = signedInManager()
        run { auth.signOut() }
        assertEquals(AuthStatus.SignedOut, auth.status.value)
        assertFalse(AuthStateStore(context).exists)
        assertNull(run { auth.current() })
    }

    private companion object {
        const val REDIRECT = "https://journey.seonology.com/auth/mobile-callback"
        const val INVALID_GRANT = """{"error":"invalid_grant","error_description":"Token is not active"}"""
    }
}
