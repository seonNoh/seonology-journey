package com.seonology.journey.core.network

import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json
import okhttp3.Authenticator
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.Interceptor
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.Route
import retrofit2.HttpException
import retrofit2.Retrofit
import retrofit2.converter.kotlinx.serialization.asConverterFactory
import java.io.IOException
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Qualifier
import javax.inject.Singleton

/** 끝에 `/api/v1/`이 붙은 주소 */
data class ApiBase(val url: String)

/**
 * `:core:auth`가 구현한다. 세 함수 모두 휴대폰의 자료를 지우지 않는다.
 * 인증 서버에 연결하지 못하면 [IOException]을 던진다. 그 요청은 로그인 만료가 아니라 연결 오류로 처리된다.
 */
interface TokenSource {
    /** 지금 쓸 토큰. 만료가 가까우면 새로 받는다. 로그인이 필요하면 null이다. */
    suspend fun current(): String?

    /** [rejected]가 여전히 현재 토큰일 때만 새로 받는다. 다시 로그인해야 하면 null이다. */
    suspend fun refresh(rejected: String?): String?

    /** 방금 새로 받은 [token]도 서버가 거절했다. */
    suspend fun rejected(token: String) = Unit
}

/** API 요청에만 토큰을 붙인다. 서명 주소(R2)로 보내는 요청에는 붙이지 않는다. */
class AuthInterceptor(private val tokens: TokenSource, private val base: ApiBase) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val request = chain.request()
        val token = if (request.url.toString().startsWith(base.url)) runBlocking { tokens.current() } else null
        return chain.proceed(token?.let { request.withToken(it) } ?: request)
    }
}

/** 401을 받으면 토큰을 한 번 갱신해 같은 요청을 다시 보낸다. 여러 요청이 함께 401을 받아도 갱신은 [TokenSource]의 잠금 안에서 한 번만 한다. */
class TokenAuthenticator(private val tokens: TokenSource) : Authenticator {
    override fun authenticate(route: Route?, response: Response): Request? {
        // 토큰을 붙이지 않은 요청(서명 주소)에는 토큰을 보내지 않는다.
        val rejected = response.request.header("Authorization")?.removePrefix("Bearer ") ?: return null
        if (response.priorResponse?.code == 401) {
            runBlocking { tokens.rejected(rejected) }
            return null
        }
        return runBlocking { tokens.refresh(rejected) }?.let { response.request.withToken(it) }
    }
}

private fun Request.withToken(token: String) = newBuilder().header("Authorization", "Bearer $token").build()

/** 서버와 같은 JSON 규칙. 서버가 추가한 칸은 무시하고, 값이 null인 칸은 보내지 않는다. */
val ApiJson: Json = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
    encodeDefaults = true
    coerceInputValues = true
}

/** WebSocket 주소. REST 주소와 호스트가 같고 경로는 `/ws/v1/`이다. */
class WsUrlBuilder @Inject constructor(base: ApiBase) {
    private val root = base.url.toHttpUrl()

    /** 모든 자료의 변경 신호. [deviceId]를 주면 연결된 동안 서버가 그 휴대폰에 푸시를 보내지 않는다. */
    fun sync(deviceId: String? = null): String = url("sync", deviceId)

    /** 여행 하나의 위치 공유와 현장 알림 */
    fun trip(tripId: String, deviceId: String? = null): String = url("trips/$tripId", deviceId)

    private fun url(path: String, deviceId: String?): String {
        val http: HttpUrl = root.newBuilder().encodedPath("/ws/v1/").addPathSegments(path)
            .apply { deviceId?.let { addQueryParameter("deviceId", it) } }.build()
        return http.toString().replaceFirst("http", "ws")
    }
}

/** 요청이 실패한 이유. 문구는 화면이 정한다. */
sealed interface ApiFailure {
    data object Offline : ApiFailure
    data object Unauthorized : ApiFailure
    data class Http(val code: Int) : ApiFailure
    data object Malformed : ApiFailure

    companion object {
        fun from(error: Throwable): ApiFailure = when (error) {
            is HttpException -> if (error.code() == 401) Unauthorized else Http(error.code())
            is PageLimitException -> Http(400)
            is SerializationException -> Malformed
            else -> Offline
        }
    }
}

/** 토큰을 붙이지 않는 클라이언트. 서명 주소로 파일을 올리거나 WebSocket을 열 때 쓴다. */
@Qualifier
@Retention(AnnotationRetention.BINARY)
annotation class PlainClient

@Module
@InstallIn(SingletonComponent::class)
object NetworkModule {
    @Provides
    fun json(): Json = ApiJson

    @Provides
    @Singleton
    fun client(tokens: TokenSource, base: ApiBase): OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(30, TimeUnit.SECONDS)
        .addInterceptor(PageLimitInterceptor(base))
        .addInterceptor(AuthInterceptor(tokens, base))
        .authenticator(TokenAuthenticator(tokens))
        .build()

    @Provides
    @Singleton
    @PlainClient
    fun plainClient(): OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(60, TimeUnit.SECONDS)
        .writeTimeout(120, TimeUnit.SECONDS)
        .pingInterval(30, TimeUnit.SECONDS)
        .build()

    @Provides
    @Singleton
    fun retrofit(client: OkHttpClient, base: ApiBase, json: Json): Retrofit = Retrofit.Builder()
        .baseUrl(base.url)
        .client(client)
        .addConverterFactory(json.asConverterFactory("application/json".toMediaType()))
        .build()

    @Provides
    @Singleton
    fun journeyApi(retrofit: Retrofit): JourneyApi = retrofit.create(JourneyApi::class.java)
}
