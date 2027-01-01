package com.seonology.journey.feature.places.history

import com.seonology.journey.core.database.VisitBatchDao
import com.seonology.journey.core.database.VisitBatchRow
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.PlacesApi
import com.seonology.journey.core.sync.SyncTrigger
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.jsonObject
import retrofit2.HttpException
import java.io.IOException
import javax.inject.Inject
import javax.inject.Singleton

/** 이번에 보낸 방문의 결과. [duplicates]는 이미 있던 방문, [skipped]는 서버가 기록 제외 구역으로 판단한 방문이다. */
data class SentVisits(val created: Int = 0, val duplicates: Int = 0, val skipped: Int = 0) {
    val total: Int get() = created + duplicates + skipped
}

/**
 * `visit_batch`에 저장한 묶음을 차례로 보낸다.
 * 다시 보낼 때도 저장한 본문과 키를 그대로 쓰므로, 응답을 받지 못한 묶음을 다시 보내도 방문이 두 번 생기지 않는다.
 */
@Singleton
class VisitBatchRunner @Inject constructor(private val dao: VisitBatchDao, private val api: PlacesApi, private val sync: SyncTrigger) {
    private val mutex = Mutex()
    private val results = MutableStateFlow(SentVisits())
    val sent: StateFlow<SentVisits> = results.asStateFlow()

    fun forget() {
        results.value = SentVisits()
    }

    /** 보낼 수 있는 묶음을 모두 보낸다. 나중에 다시 실행해야 하면 false이다. */
    suspend fun run(): Boolean = mutex.withLock {
        while (true) {
            val row = dao.next(System.currentTimeMillis()) ?: break
            when (send(row)) {
                Result.SENT -> {
                    // 본문에는 방문의 위치가 들어 있다. 보낸 뒤에는 남기지 않는다.
                    dao.save(row.copy(state = VisitBatchRow.DONE))
                    dao.delete(VisitBatchRow.DONE)
                    sync.request()
                }

                Result.REJECTED -> dao.save(row.copy(state = VisitBatchRow.FAILED, attempts = row.attempts + 1))

                Result.LATER -> {
                    dao.save(row.copy(attempts = row.attempts + 1))
                    return false
                }

                Result.SIGNED_OUT -> return true // 다시 로그인하면 `VisitBatchStarter.resume`이 이어서 보낸다
            }
        }
        dao.observeCounts().first().waiting == 0 // 남아 있으면 아직 보내지 않은 여행을 기다리는 묶음이다
    }

    /** 로그아웃할 때 자료를 지운다. 전송이 멈춘 뒤에 지우므로 앞사람의 묶음이 다시 저장되지 않는다. */
    suspend fun clear(wipe: suspend () -> Unit) = mutex.withLock {
        wipe()
        forget()
    }

    /** [LATER]는 잠시 뒤에 같은 내용을 다시 보내고, [REJECTED]는 다시 보내도 결과가 같다. */
    private enum class Result { SENT, LATER, REJECTED, SIGNED_OUT }

    private suspend fun send(row: VisitBatchRow): Result = try {
        val result = api.importVisits(ApiJson.parseToJsonElement(row.body).jsonObject, row.id)
        results.update { SentVisits(it.created + result.created, it.duplicates + result.duplicates, it.skipped + result.skippedPrivate) }
        Result.SENT
    } catch (e: CancellationException) {
        throw e
    } catch (e: HttpException) {
        // 409는 같은 키의 앞선 요청이 처리되는 중일 때 나온다.
        when (val code = e.code()) {
            401 -> Result.SIGNED_OUT
            408, 409, 425, 429 -> Result.LATER
            else -> if (code in 400..499 || code == 501) Result.REJECTED else Result.LATER
        }
    } catch (_: SerializationException) {
        Result.LATER // 와이파이 로그인 화면처럼 JSON이 아닌 응답
    } catch (_: IOException) {
        Result.LATER
    }
}
