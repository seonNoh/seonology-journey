package com.seonology.journey.feature.media.player

import android.content.Context
import androidx.annotation.OptIn
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.util.UnstableApi
import androidx.media3.database.StandaloneDatabaseProvider
import androidx.media3.datasource.DataSource
import androidx.media3.datasource.HttpDataSource
import androidx.media3.datasource.cache.CacheDataSource
import androidx.media3.datasource.cache.LeastRecentlyUsedCacheEvictor
import androidx.media3.datasource.cache.SimpleCache
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.exoplayer.upstream.DefaultLoadErrorHandlingPolicy
import androidx.media3.exoplayer.upstream.LoadErrorHandlingPolicy
import com.seonology.journey.core.network.PlainClient
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import java.io.File
import javax.inject.Inject
import javax.inject.Singleton

/**
 * 재생할 파일의 종류와 주소. 캐시 키는 사진처럼 `사진 번호:종류`이다.
 * 종류가 다르면 내용도 다르므로, 재생본이 없어 원본을 재생할 때는 `original`을 쓴다. 같은 키를 쓰면 나중에 생긴 재생본과 섞인다.
 */
internal data class PlaybackSource(val kind: String, val url: String) {
    @OptIn(UnstableApi::class)
    fun mediaItem(id: String): MediaItem = MediaItem.Builder().setMediaId(id).setUri(url).setCustomCacheKey(cacheKey(id, kind)).build()

    companion object {
        const val PLAYBACK = "playback"
        const val PREVIEW = "preview"
        const val ORIGINAL = "original"

        fun cacheKey(id: String, kind: String) = "$id:$kind"
    }
}

/** 서버가 거절한 주소(만료된 서명 주소는 403)는 다시 보내도 같으므로 바로 알린다. 기본 정책은 몇 초 동안 같은 주소를 되풀이한다. */
@OptIn(UnstableApi::class)
private object NoRetryOnRefusal : DefaultLoadErrorHandlingPolicy() {
    override fun getRetryDelayMsFor(info: LoadErrorHandlingPolicy.LoadErrorInfo): Long {
        val code = (info.exception as? HttpDataSource.InvalidResponseCodeException)?.responseCode
        return if (code != null && code in 400..499) C.TIME_UNSET else super.getRetryDelayMsFor(info)
    }
}

/** 재생한 동영상의 디스크 캐시 1GB. 가장 오래전에 본 것부터 지운다. 캐시 폴더는 프로세스에서 한 번만 열 수 있으므로 하나만 둔다. */
@OptIn(UnstableApi::class)
@Singleton
class PlaybackCache @Inject constructor(@param:ApplicationContext private val context: Context, @param:PlainClient private val client: OkHttpClient) {
    private val dir get() = File(context.cacheDir, "playback")
    private val database by lazy { StandaloneDatabaseProvider(context) }
    private var opened: SimpleCache? = null

    /** 주 스레드에서만 쓴다. */
    private val players = mutableSetOf<ExoPlayer>()

    @Synchronized
    internal fun cache(): SimpleCache = opened ?: SimpleCache(dir, LeastRecentlyUsedCacheEvictor(MAX_BYTES), database).also { opened = it }

    /** 주소가 만료됐거나 인터넷이 없어도 캐시에 있는 부분은 재생한다. 서명 주소로 받으므로 로그인 토큰을 붙이지 않는다. */
    internal fun dataSources(): DataSource.Factory = DataSource.Factory {
        CacheDataSource.Factory().setCache(cache()).setUpstreamDataSourceFactory(OkHttpDataSource.Factory(client))
            .setFlags(CacheDataSource.FLAG_IGNORE_CACHE_ON_ERROR).createDataSource()
    }

    /** 다 쓴 재생기는 [release]로 돌려준다. [silent]이면 소리를 내지 않고, 듣던 음악도 멈추지 않는다. */
    internal fun player(silent: Boolean = false): ExoPlayer = ExoPlayer.Builder(context)
        .setMediaSourceFactory(DefaultMediaSourceFactory(dataSources()).setLoadErrorHandlingPolicy(NoRetryOnRefusal))
        .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MOVIE).build(), !silent)
        .setHandleAudioBecomingNoisy(!silent)
        .build().also {
            if (silent) it.volume = 0f
            players += it
        }

    internal fun release(player: ExoPlayer) {
        players -= player
        player.release()
    }

    /** 로그아웃할 때 부른다. 재생을 멈추고 받아 둔 동영상을 모두 지운다. 다음에 재생하면 빈 캐시로 다시 시작한다. */
    suspend fun clearPlaybackCache() {
        withContext(Dispatchers.Main.immediate) {
            players.forEach {
                it.stop()
                it.clearMediaItems()
            }
        }
        withContext(Dispatchers.IO) { wipe() }
    }

    @Synchronized
    private fun wipe() {
        opened?.release()
        opened = null
        SimpleCache.delete(dir, database)
        dir.deleteRecursively()
    }

    internal companion object {
        const val MAX_BYTES = 1024L * 1024 * 1024
    }
}
