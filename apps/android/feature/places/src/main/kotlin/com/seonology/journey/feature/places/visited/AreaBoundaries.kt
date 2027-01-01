package com.seonology.journey.feature.places.visited

import android.content.Context
import com.seonology.journey.core.network.PlainClient
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import java.io.File
import java.io.IOException
import javax.inject.Inject

/**
 * 시·군·구 경계 파일. 고른 도도부현의 파일만 받아 휴대폰에 두고, 인터넷이 없을 때도 쓴다.
 * 받은 파일의 목록에서 다녀온 지역을 짐작할 수 있으므로 로그아웃할 때 [clear]로 지운다.
 */
class AreaBoundaries @Inject constructor(@param:ApplicationContext private val context: Context, @param:PlainClient private val client: OkHttpClient) {
    private val folder get() = File(context.filesDir, "areas")

    /** 휴대폰에 있는 경계. 없거나 읽을 수 없으면 null이다. */
    suspend fun saved(name: String): AreaMap? = withContext(Dispatchers.IO) { read(name) }

    /** 받은 지 오래됐는지. 행정구역은 해마다 바뀌므로 가끔 다시 받는다. */
    suspend fun stale(name: String, now: Long = System.currentTimeMillis()): Boolean =
        withContext(Dispatchers.IO) { now - File(folder, name).lastModified() > MAX_AGE_MILLIS }

    /** [base]는 `/areas/visited`의 `boundaries_url`이며 `/`로 끝난다. */
    suspend fun fetch(base: String, name: String): Result<AreaMap> = withContext(Dispatchers.IO) {
        try {
            val url = checkNotNull("${base.trimEnd('/')}/".toHttpUrl().resolve(name))
            val text = client.newCall(Request.Builder().url(url).build()).execute().use { response ->
                if (!response.isSuccessful) throw IOException("boundaries_${response.code}")
                response.body.string()
            }
            // 파일이 없을 때 웹 서버가 첫 화면의 HTML을 200으로 보낼 수 있다. 읽을 수 있는 경계만 저장한다.
            val map = AreaMap.parse(text)
            folder.mkdirs()
            val temporary = File(folder, "$name.part")
            temporary.writeText(text)
            if (!temporary.renameTo(File(folder, name))) temporary.delete()
            Result.success(map)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    suspend fun clear() {
        withContext(Dispatchers.IO) { folder.deleteRecursively() }
    }

    private fun read(name: String): AreaMap? = File(folder, name).takeIf { it.isFile }?.let { file -> runCatching { AreaMap.parse(file.readText()) }.getOrNull() }

    companion object {
        private const val MAX_AGE_MILLIS = 90L * 24 * 60 * 60 * 1000

        /** 한국은 파일이 하나이고, 일본은 도도부현 번호(`01`~`47`)마다 하나이다. */
        fun fileName(prefecture: String?): String = if (prefecture == null) "kr.topojson" else "jp-$prefecture.topojson"
    }
}
