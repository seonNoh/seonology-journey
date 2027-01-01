package com.seonology.journey.core.sync

import android.content.Context
import androidx.core.content.edit
import com.seonology.journey.core.network.ApiFailure
import com.seonology.journey.core.network.PlacesApi
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import javax.inject.Inject
import javax.inject.Singleton

/**
 * 서버에 장소 기능이 있는지. 501을 받으면 메뉴를 숨기고, 성공하면 다시 보인다.
 * 다른 오류와 오프라인에서는 마지막으로 확인한 값을 유지한다. 확인한 적이 없으면 보인다.
 */
@Singleton
class PlacesAvailability @Inject constructor(@ApplicationContext context: Context, private val api: PlacesApi) {
    private val prefs = context.getSharedPreferences("journey_places", Context.MODE_PRIVATE)
    private val state = MutableStateFlow(prefs.getBoolean(AVAILABLE, true))
    val available: StateFlow<Boolean> = state.asStateFlow()

    /** 앱이 화면에 나올 때 부른다. */
    suspend fun refresh() {
        val answer = try {
            api.listPlaces(limit = 1)
            true
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (ApiFailure.from(e) != ApiFailure.Http(501)) return
            false
        }
        state.value = answer
        prefs.edit { putBoolean(AVAILABLE, answer) }
    }

    private companion object {
        const val AVAILABLE = "available"
    }
}
