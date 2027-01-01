package com.seonology.journey.core.network

import com.seonology.journey.api.model.Account
import com.seonology.journey.api.model.AccountPage
import com.seonology.journey.api.model.BalanceRequest
import com.seonology.journey.api.model.BatchResult
import com.seonology.journey.api.model.BudgetDraft
import com.seonology.journey.api.model.BudgetPage
import com.seonology.journey.api.model.BudgetReplaceRequest
import com.seonology.journey.api.model.CategoryRulePage
import com.seonology.journey.api.model.FxRates
import com.seonology.journey.api.model.HouseholdSettings
import com.seonology.journey.api.model.LedgerCategoryPage
import com.seonology.journey.api.model.LedgerSummary
import com.seonology.journey.api.model.MerchantPage
import com.seonology.journey.api.model.PriceHistoryPage
import com.seonology.journey.api.model.Receipt
import com.seonology.journey.api.model.ReceiptConfirmRequest
import com.seonology.journey.api.model.ReceiptConfirmResult
import com.seonology.journey.api.model.ReceiptPage
import com.seonology.journey.api.model.ReceiptReviewState
import com.seonology.journey.api.model.ReceiptScan
import com.seonology.journey.api.model.ReceiptScanCreateRequest
import com.seonology.journey.api.model.ReceiptScanCreated
import com.seonology.journey.api.model.ReviewKind
import com.seonology.journey.api.model.ReviewPage
import com.seonology.journey.api.model.ReviewState
import com.seonology.journey.api.model.Settlement
import com.seonology.journey.api.model.SettlementCreateRequest
import com.seonology.journey.api.model.SettlementPage
import com.seonology.journey.api.model.SettlementPreview
import com.seonology.journey.api.model.Transaction
import com.seonology.journey.api.model.TransactionBatchRequest
import com.seonology.journey.api.model.TransactionPage
import com.seonology.journey.api.model.TransactionType
import com.seonology.journey.api.model.TripLedgerSummary
import com.seonology.journey.api.model.UploadTarget
import com.seonology.journey.api.model.VersionedRequest
import com.seonology.journey.core.model.Uuid7
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import okhttp3.Call
import okhttp3.Callback
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.asRequestBody
import retrofit2.Response
import retrofit2.Retrofit
import retrofit2.http.Body
import retrofit2.http.DELETE
import retrofit2.http.GET
import retrofit2.http.Header
import retrofit2.http.PATCH
import retrofit2.http.POST
import retrofit2.http.PUT
import retrofit2.http.Path
import retrofit2.http.Query
import java.io.File
import java.io.IOException
import javax.inject.Inject
import javax.inject.Singleton
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/**
 * 가계부와 영수증의 요청 가운데 전송 대기열을 거치지 않는 것.
 *
 * 거래, 계정, 분류, 가게, 규칙, 가구 설정, 영수증의 만들기·수정·삭제와 확정·제외는 인터넷이 없어도 저장되도록 `:core:sync`의 `LedgerEdits`를 쓴다.
 * 예산은 한 달이나 한 여행을 통째로 바꾸고([replaceBudgets]), 여러 건 처리([batchTransactions])는 응답을 보고 남은 건을 알려야 하므로 온라인에서만 보낸다.
 *
 * 만들기 요청은 본문의 `id`에 UUIDv7을 넣는다. `key`를 정하지 않으면 부를 때마다 새 키를 쓴다. 다시 보낼 수 있는 요청은 처음에 쓴 키를 저장해 두고 넘긴다.
 */
interface LedgerApi {
    @GET("household/settings")
    suspend fun householdSettings(): HouseholdSettings

    /** 집 위치를 지울 때는 `home`에 null이 들어가야 하므로 [patchBody]로 만든다. */
    @PATCH("household/settings")
    suspend fun patchHouseholdSettings(@Body body: JsonObject, @Header("Idempotency-Key") key: String = Uuid7.next()): HouseholdSettings

    @GET("ledger/accounts")
    suspend fun listAccounts(
        @Query("include_closed") includeClosed: Boolean? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): AccountPage

    /** 실제 잔액에 맞춘다. 차이는 서버가 조정 거래로 만든다. */
    @POST("ledger/accounts/{id}/balance")
    suspend fun adjustBalance(@Path("id") id: String, @Body body: BalanceRequest, @Header("Idempotency-Key") key: String = Uuid7.next()): Account

    @GET("ledger/categories")
    suspend fun listCategories(@Query("cursor") cursor: String? = null, @Query("limit") limit: Int = PAGE_LIMIT): LedgerCategoryPage

    @GET("ledger/merchants")
    suspend fun listMerchants(
        @Query("q") q: String? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): MerchantPage

    @GET("ledger/rules")
    suspend fun listRules(@Query("cursor") cursor: String? = null, @Query("limit") limit: Int = PAGE_LIMIT): CategoryRulePage

    /** 휴대폰에 없는 옛 거래와 휴지통. `totals.hidden_count`는 상대가 개인으로 둔 거래의 수이다. */
    @GET("ledger/transactions")
    suspend fun listTransactions(
        @Query("from") from: String? = null,
        @Query("to") to: String? = null,
        @Query("type") type: TransactionType? = null,
        @Query("category") category: String? = null,
        @Query("account") account: String? = null,
        @Query("trip") trip: String? = null,
        @Query("place") place: String? = null,
        @Query("payer") payer: String? = null,
        @Query("review") review: ReviewState? = null,
        @Query("q") q: String? = null,
        @Query("min_minor_jpy") minMinorJpy: Long? = null,
        @Query("deleted") deleted: Boolean? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): TransactionPage

    @GET("ledger/transactions/{id}")
    suspend fun transaction(@Path("id") id: String): Transaction

    @POST("ledger/transactions:batch")
    suspend fun batchTransactions(@Body body: TransactionBatchRequest, @Header("Idempotency-Key") key: String = Uuid7.next()): BatchResult

    /** [month]는 `2027-01` */
    @GET("ledger/summary")
    suspend fun summary(@Query("month") month: String): LedgerSummary

    /** [month]는 그달 첫날(`2027-01-01`)이다. [month]와 [tripId] 가운데 하나만 보낸다. */
    @GET("ledger/budgets")
    suspend fun listBudgets(
        @Query("month") month: String? = null,
        @Query("trip_id") tripId: String? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): BudgetPage

    @PUT("ledger/budgets")
    suspend fun replaceBudgets(@Body body: BudgetReplaceRequest, @Header("Idempotency-Key") key: String = Uuid7.next()): BudgetPage

    /**
     * 날짜별 기준 환율. 서버가 엔을 기준으로 저장하므로 `base=JPY`, `quotes=KRW,USD`로 부르고 `fx_rates`에 받은 그대로 저장한다.
     * 값은 문자열이다. `BigDecimal`로만 읽는다.
     */
    @GET("ledger/fx")
    suspend fun fxRates(@Query("date") date: String, @Query("base") base: String, @Query("quotes") quotes: String): FxRates

    @GET("ledger/settlement")
    suspend fun previewSettlement(@Query("from") from: String, @Query("to") to: String): SettlementPreview

    @GET("ledger/settlements")
    suspend fun listSettlements(@Query("cursor") cursor: String? = null, @Query("limit") limit: Int = PAGE_LIMIT): SettlementPage

    @POST("ledger/settlements")
    suspend fun createSettlement(@Body body: SettlementCreateRequest, @Header("Idempotency-Key") key: String = Uuid7.next()): Settlement

    @GET("trips/{tripId}/ledger")
    suspend fun tripLedger(@Path("tripId") tripId: String): TripLedgerSummary

    @GET("trips/{tripId}/budget-draft")
    suspend fun tripBudgetDraft(@Path("tripId") tripId: String): BudgetDraft

    /** 영수증 등록. 응답의 주소로 [ReceiptStorage.put]을 부른 뒤 [submitReceiptScan]으로 끝낸다. */
    @POST("receipt-scans")
    suspend fun createReceiptScan(@Body body: ReceiptScanCreateRequest, @Header("Idempotency-Key") key: String): ReceiptScanCreated

    @GET("receipt-scans/{id}")
    suspend fun receiptScan(@Path("id") id: String): ReceiptScan

    @POST("receipt-scans/{id}/submit")
    suspend fun submitReceiptScan(@Path("id") id: String, @Header("Idempotency-Key") key: String): ReceiptScan

    @POST("receipt-scans/{id}/retry")
    suspend fun retryReceiptScan(@Path("id") id: String, @Header("Idempotency-Key") key: String = Uuid7.next()): ReceiptScan

    @DELETE("receipt-scans/{id}")
    suspend fun deleteReceiptScan(@Path("id") id: String, @Header("Idempotency-Key") key: String = Uuid7.next()): Response<Unit>

    @GET("receipts")
    suspend fun listReceipts(
        @Query("state") state: ReceiptReviewState? = null,
        @Query("trip") trip: String? = null,
        @Query("from") from: String? = null,
        @Query("to") to: String? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): ReceiptPage

    /** 사진의 서명 주소는 만료되므로 상세 화면을 열 때 다시 읽는다. */
    @GET("receipts/{id}")
    suspend fun receipt(@Path("id") id: String): Receipt

    @POST("receipts/{id}/confirm")
    suspend fun confirmReceipt(
        @Path("id") id: String,
        @Body body: ReceiptConfirmRequest,
        @Header("Idempotency-Key") key: String = Uuid7.next(),
    ): ReceiptConfirmResult

    @POST("receipts/{id}/reject")
    suspend fun rejectReceipt(@Path("id") id: String, @Body body: VersionedRequest, @Header("Idempotency-Key") key: String = Uuid7.next()): Receipt

    /** 품목별 가격 이력 */
    @GET("receipt-items")
    suspend fun searchReceiptItems(
        @Query("q") q: String,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): PriceHistoryPage

    @GET("review")
    suspend fun listReview(
        @Query("kind") kind: ReviewKind? = null,
        @Query("mine") mine: Boolean? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): ReviewPage
}

/**
 * 고칠 칸만 담은 본문. 값이 null인 칸은 `null`로 보내 서버의 값을 비운다.
 *
 * [ApiJson]은 `explicitNulls = false`라서 생성된 `...PatchRequest`의 null인 칸이 빠지고, 서버는 그 칸을 고치지 않는다.
 * 메모나 여행 연결처럼 비울 수 있는 칸은 이 함수로 만든 [JsonObject]를 [ApiJson]으로 보내거나 `SyncEngine.save`의 `fields`에 넣는다.
 *
 * `patchBody("note" to null, "one_off" to JsonPrimitive(true))`
 */
fun patchBody(vararg fields: Pair<String, JsonElement?>): JsonObject = JsonObject(fields.associate { (key, value) -> key to (value ?: JsonNull) })

/** 서명 주소가 돌려준 오류. 403이면 주소가 만료된 것이므로 새 주소를 받아야 한다. */
class ReceiptStorageException(val code: Int) : IOException("storage_$code")

/** 영수증 파일을 서명 주소로 올린다. 토큰을 붙이지 않는 [PlainClient]를 쓴다. */
class ReceiptStorage @Inject constructor(@param:PlainClient private val client: OkHttpClient) {
    suspend fun put(target: UploadTarget, file: File, mimeType: String) = put(target.url, target.headers, file, mimeType)

    suspend fun put(url: String, headers: Map<String, String>, file: File, mimeType: String) {
        val request = Request.Builder().url(url).put(file.asRequestBody(mimeType.toMediaType()))
            .apply { headers.forEach { (name, value) -> header(name, value) } }.build()
        val code = client.newCall(request).status()
        if (code !in 200..299) throw ReceiptStorageException(code)
    }

    /** 작업이 취소되면 전송도 바로 멈춘다. */
    private suspend fun Call.status(): Int = suspendCancellableCoroutine { continuation ->
        continuation.invokeOnCancellation { cancel() }
        enqueue(
            object : Callback {
                override fun onFailure(call: Call, e: IOException) = continuation.resumeWithException(e)
                override fun onResponse(call: Call, response: okhttp3.Response) = continuation.resume(response.use { it.code })
            },
        )
    }
}

@Module
@InstallIn(SingletonComponent::class)
object LedgerApiModule {
    @Provides
    @Singleton
    fun ledgerApi(retrofit: Retrofit): LedgerApi = retrofit.create(LedgerApi::class.java)
}
