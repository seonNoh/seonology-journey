package com.seonology.journey.data.remote

import com.seonology.journey.BuildConfig
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.SerializationException
import okhttp3.Interceptor
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Response
import retrofit2.HttpException
import retrofit2.Retrofit
import retrofit2.converter.kotlinx.serialization.asConverterFactory
import java.io.IOException
import java.util.concurrent.TimeUnit

/** Access Token 을 붙이는 OkHttp 인터셉터. 토큰은 AuthManager 가 갱신한다. */
class BearerInterceptor(private val token: suspend () -> String) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val accessToken = try {
            runBlocking { token() }
        } catch (e: Exception) {
            throw IOException("인증 토큰을 얻지 못했다", e)
        }
        return chain.proceed(
            chain.request().newBuilder().header("Authorization", "Bearer $accessToken").build(),
        )
    }
}

/**
 * API 응답이 401 이면 단일 종료 처리를 깨운다(설계서 4장의 강제 로그아웃).
 * Access Token 은 만료 전에 갱신하므로 401 은 서버가 토큰을 받지 않는다는 뜻이다.
 */
class UnauthorizedInterceptor(private val onUnauthorized: () -> Unit) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val response = chain.proceed(chain.request())
        if (response.code == 401) onUnauthorized()
        return response
    }
}

object Network {
    /** 서명 URL(R2)로 직접 올릴 때 쓰는 클라이언트. 인증 헤더를 붙이지 않는다. */
    val plainClient: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(60, TimeUnit.SECONDS)
        .writeTimeout(120, TimeUnit.SECONDS)
        .build()

    fun authedClient(token: suspend () -> String, onUnauthorized: () -> Unit = {}): OkHttpClient = plainClient.newBuilder()
        .addInterceptor(UnauthorizedInterceptor(onUnauthorized))
        .addInterceptor(BearerInterceptor(token))
        .pingInterval(30, TimeUnit.SECONDS)
        .build()

    fun api(client: OkHttpClient, baseUrl: String = BuildConfig.API_BASE): JourneyApi = Retrofit.Builder()
        .baseUrl(baseUrl.trimEnd('/') + "/")
        .client(client)
        .addConverterFactory(ApiJson.asConverterFactory("application/json".toMediaType()))
        .build()
        .create(JourneyApi::class.java)

    /** REST 기준 주소에서 WebSocket 방 주소를 만든다(설계서 7.2). 푸시 등록 ID 가 있으면 `deviceId` 로 붙인다. */
    fun tripRoomUrl(tripId: String, deviceId: String? = null, baseUrl: String = BuildConfig.API_BASE): String {
        val base = baseUrl.trimEnd('/')
        val ws = when {
            base.startsWith("https://") -> "wss://" + base.removePrefix("https://")
            base.startsWith("http://") -> "ws://" + base.removePrefix("http://")
            else -> base
        }
        val room = "$ws/ws/v1/trips/$tripId"
        return if (deviceId == null) room else "$room?deviceId=${java.net.URLEncoder.encode(deviceId, "UTF-8")}"
    }
}

/** 네트워크 실패를 화면 문구로 나눈다. */
sealed interface ApiFailure {
    data object Offline : ApiFailure
    data object Unauthorized : ApiFailure
    data class Http(val code: Int) : ApiFailure
    data object Malformed : ApiFailure

    companion object {
        fun from(t: Throwable): ApiFailure = when (t) {
            is HttpException -> if (t.code() == 401) Unauthorized else Http(t.code())
            is SerializationException -> Malformed
            is IOException -> if (t.cause is com.seonology.journey.auth.AuthRequiredException) Unauthorized else Offline
            is com.seonology.journey.auth.AuthRequiredException -> Unauthorized
            else -> Offline
        }
    }
}
