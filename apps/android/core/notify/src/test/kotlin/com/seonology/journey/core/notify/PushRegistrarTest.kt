package com.seonology.journey.core.notify

import android.content.Context
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.network.TokenSource
import kotlinx.coroutines.runBlocking
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import okio.Buffer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.io.IOException

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class PushRegistrarTest {
    private val context: Context = RuntimeEnvironment.getApplication()
    private val prefs = context.getSharedPreferences("journey_push", Context.MODE_PRIVATE)
    private val requests = mutableListOf<String>()
    private var offline = false
    private var issued = 0
    private var signedIn = true

    private val auth = object : TokenSource {
        override suspend fun current(): String? = "token".takeIf { signedIn }
        override suspend fun refresh(rejected: String?): String? = null
    }

    private class Tokens(override var available: Boolean = true, var token: String = "fcm-1") : PushTokens {
        var deleted = 0
        override suspend fun current(): String? = token
        override suspend fun delete() {
            deleted++
        }
    }

    private val tokens = Tokens()

    /** 서버 대신 등록 번호를 차례로 돌려준다. */
    private val api: JourneyApi = run {
        val base = ApiBase("http://localhost/api/v1/")
        val client = OkHttpClient.Builder().addInterceptor { chain ->
            if (offline) throw IOException("offline")
            val request = chain.request()
            val body = request.body?.let { Buffer().also(it::writeTo).readUtf8() }.orEmpty()
            requests += "${request.method} ${request.url.encodedPath.removePrefix("/api/v1/")} $body".trim()
            val created = request.method == "POST"
            Response.Builder().request(request).protocol(Protocol.HTTP_1_1).code(if (created) 201 else 204).message("")
                .body((if (created) """{"deviceId":"device-${++issued}"}""" else "").toResponseBody("application/json".toMediaType())).build()
        }.build()
        NetworkModule.journeyApi(NetworkModule.retrofit(client, base, ApiJson))
    }

    private fun registrar() = PushRegistrar(context, api, auth, tokens)

    @Before
    fun clear() {
        prefs.edit().clear().commit()
    }

    @Test
    fun `한 번 등록하고 같은 토큰은 다시 보내지 않는다`() = runBlocking {
        val registrar = registrar()
        registrar.registerCurrent()
        registrar.registerCurrent()
        assertEquals(listOf("""POST push/devices {"provider":"fcm","token":"fcm-1"}"""), requests)
        assertEquals("device-1", registrar.deviceId())
        assertEquals("fcm-1", prefs.getString("fcm_token", null))
    }

    @Test
    fun `1_15_1이 저장한 등록을 이어서 쓴다`() = runBlocking {
        prefs.edit().putString("device_id", "old-device").putString("fcm_token", "fcm-1").commit()
        val registrar = registrar()
        registrar.registerCurrent()
        assertTrue(requests.isEmpty())
        assertEquals("old-device", NotifyModule.device(registrar).id())
    }

    @Test
    fun `토큰이 바뀌면 새로 등록한 뒤 앞의 등록을 지운다`() = runBlocking {
        val registrar = registrar()
        registrar.registerCurrent()
        registrar.tokenChanged("fcm-2").join()
        assertEquals("device-2", registrar.deviceId())
        assertEquals("DELETE push/devices/device-1", requests.last())
    }

    @Test
    fun `연결이 없으면 다음에 다시 등록한다`() = runBlocking {
        offline = true
        val registrar = registrar()
        registrar.registerCurrent()
        assertNull(registrar.deviceId())
        offline = false
        registrar.registerCurrent()
        assertEquals("device-1", registrar.deviceId())
    }

    @Test
    fun `로그인하지 않았거나 Firebase 설정이 없으면 아무것도 보내지 않는다`() = runBlocking {
        signedIn = false
        registrar().registerCurrent()
        signedIn = true
        tokens.available = false
        val registrar = registrar()
        registrar.registerCurrent()
        registrar.unregister()
        assertTrue(requests.isEmpty())
        assertEquals(0, tokens.deleted)
    }

    @Test
    fun `로그아웃하면 연결이 없어도 휴대폰의 등록과 토큰을 지운다`() = runBlocking {
        val registrar = registrar()
        registrar.registerCurrent()
        offline = true
        registrar.unregister()
        assertNull(registrar.deviceId())
        assertNull(prefs.getString("fcm_token", null))
        assertEquals(1, tokens.deleted)
    }

    @Test
    fun `google-services 없이도 만들 수 있다`() {
        assertEquals(false, FirebasePushTokens(context).available)
    }
}
