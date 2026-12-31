package com.seonology.journey.core.notify

import com.seonology.journey.api.model.UserSettings
import com.seonology.journey.core.database.UserSettingsDao
import com.seonology.journey.core.network.ApiJson
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.first
import java.time.LocalTime
import javax.inject.Inject

/** 사용자 설정(`user_settings`)의 알림 값. 휴대폰이 만드는 알림에만 적용하며, 서버가 보내는 푸시에는 서버가 적용해야 한다. */
data class NotifyPreferences(
    val kinds: Map<String, Boolean> = emptyMap(),
    val quietFrom: LocalTime? = null,
    val quietTo: LocalTime? = null,
    val hideAmounts: Boolean = false,
) {
    /** 값이 없는 종류는 켜진 것으로 본다. */
    fun enabled(kind: String): Boolean = kinds[kind] != false

    /** 조용한 시간인지. 22:00~07:00처럼 자정을 넘길 수 있고, 끝나는 시각은 들어가지 않는다. */
    fun quiet(at: LocalTime): Boolean {
        val from = quietFrom ?: return false
        val to = quietTo ?: return false
        return if (from <= to) at >= from && at < to else at >= from || at < to
    }

    companion object {
        /** `notify`의 키. 서버와 웹이 쓰는 값이다. */
        const val DEPARTURE = "departure"
        const val NEARBY = "nearby"

        fun of(settings: UserSettings) = NotifyPreferences(settings.notify, time(settings.quietFrom), time(settings.quietTo), settings.hideAmounts)

        private fun time(value: String?) = value?.let { runCatching { LocalTime.parse(it) }.getOrNull() }
    }
}

class NotifyPreferencesSource @Inject constructor(private val dao: UserSettingsDao) {
    /** 설정을 아직 받지 못했거나 읽을 수 없으면 기본값이다. 알림을 놓치는 것보다 띄우는 편이 낫다. */
    suspend fun current(): NotifyPreferences = try {
        dao.observe().first()?.let { NotifyPreferences.of(ApiJson.decodeFromString<UserSettings>(it.payload)) } ?: NotifyPreferences()
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        NotifyPreferences()
    }
}
