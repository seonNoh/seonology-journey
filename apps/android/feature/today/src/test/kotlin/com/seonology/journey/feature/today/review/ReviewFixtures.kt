package com.seonology.journey.feature.today.review

import com.seonology.journey.core.database.CategoryRow
import com.seonology.journey.core.database.PlanCardRow
import com.seonology.journey.core.database.ReceiptRow
import com.seonology.journey.core.database.ReceiptScanRow
import com.seonology.journey.core.database.TransactionRow
import com.seonology.journey.core.database.VisitRow
import com.seonology.journey.core.network.ApiJson

/** 지어낸 자료. 서버의 `Receipt`, `Transaction`과 같은 형식이다. */
internal object ReviewFixtures {
    const val RECEIPT = "019c0000-0000-7000-8000-000000000001"
    const val SCAN = "019c0000-0000-7000-8000-000000000002"
    const val PAID = "019c0000-0000-7000-8000-000000000003"
    const val ACCOUNT = "019c0000-0000-7000-8000-000000000004"
    const val GROCERY = "019c0000-0000-7000-8000-0000000000c1"
    const val LIVING = "019c0000-0000-7000-8000-0000000000c2"
    const val EATOUT = "019c0000-0000-7000-8000-0000000000c3"
    const val TRANSPORT = "019c0000-0000-7000-8000-0000000000c4"
    const val SALARY = "019c0000-0000-7000-8000-0000000000c5"
    const val ME = "me"
    const val PARTNER = "partner"

    fun item(line: Int, minor: Int, category: String?) =
        """{"id":"019c0000-0000-7000-8000-00000000010$line","line":$line,"name_raw":"품목 $line","amount_minor":$minor,"discount_minor":0,"category_id":${quoted(category)}}"""

    fun receipt(
        version: Int = 3,
        state: String = "needs_review",
        total: Int? = 1200,
        transactionId: String? = null,
        items: List<String> = listOf(item(1, 700, GROCERY), item(2, 500, LIVING)),
        checks: String = "[]",
        unsure: String = "[]",
        matches: String = "[]",
        suggested: String? = GROCERY,
        visibility: String = "shared",
        taxMode: String = "included",
        issuedOn: String? = "2027-01-05",
    ) = """
        {"id":"$RECEIPT","scan_id":"$SCAN","seq":1,"kind":"sale","time_known":true,"taxes":[],"discounts":[],"payments":[],
         "handwritten":false,"cut_off":false,"unsure":$unsure,"checks":$checks,"items":[${items.joinToString(",")}],
         "images":[{"page":2,"url":"https://files.example/2"},{"page":1,"url":"https://files.example/1"}],
         "review_state":"$state","suggested":{"scope":"shared","matches":$matches,"category_id":${quoted(suggested)},"account_id":"$ACCOUNT"},
         "visibility":"$visibility","owner_sub":"$ME","version":$version,"created_at":"2027-01-05T10:00:00Z","transaction_id":${quoted(transactionId)},
         "merchant_name":"モリノ","merchant_ko":"모리노 마트","currency":"JPY","total_minor":$total,"tax_mode":"$taxMode","issued_on":${quoted(issuedOn)}}
    """.trimIndent()

    fun receiptRow(
        payload: String = receipt(),
        total: Long? = 1200,
        state: String = "needs_review",
        transactionId: String? = null,
        issuedOn: String? = "2027-01-05",
    ) = ReceiptRow(
        id = RECEIPT, scanId = SCAN, seq = 1, transactionId = transactionId, kind = "sale", reviewState = state, merchantName = "モリノ",
        issuedOn = issuedOn, totalMinor = total, currency = "JPY", private = false, createdAtMs = 2_000, payload = payload,
    )

    fun transaction(version: Int = 5, reviewer: String? = null, visibility: String = "shared") = """
        {"id":"$PAID","type":"expense","status":"posted","review_state":"needs_review","occurred_at":"2027-01-05T19:00:00+09:00","occurred_tz":"Asia/Tokyo",
         "booked_on":"2027-01-05","total":{"minor":800,"currency":"JPY"},"base_minor_jpy":800,"scope":"shared","visibility":"$visibility","one_off":false,"tags":[],
         "entries":[{"id":"019c0000-0000-7000-8000-000000000201","account_id":"$ACCOUNT","amount_minor":-800,"base_minor_jpy":-800,"amount_state":"final"}],
         "splits":[{"id":"019c0000-0000-7000-8000-000000000202","category_id":"$EATOUT","amount_minor":800,"currency":"JPY","base_minor_jpy":800}],
         "shares":[{"user_sub":"$ME","share_bps":5000,"owed_minor_jpy":400},{"user_sub":"$PARTNER","share_bps":5000,"owed_minor_jpy":400}],
         "receipt_ids":[],"media_ids":[],"capture_ids":[],"created_by":"$ME","version":$version,"created_at":"2027-01-05T10:00:01Z","updated_at":"2027-01-05T10:00:01Z",
         "merchant_name":"ハルカ食堂","reviewer_sub":${quoted(reviewer)}}
    """.trimIndent()

    fun transactionRow(payload: String = transaction(), private: Boolean = false) = TransactionRow(
        id = PAID, type = "expense", status = "posted", bookedOn = "2027-01-05", baseMinorJpy = 800, merchant = "ハルカ食堂", categoryId = EATOUT,
        tripId = null, private = private, payload = payload, totalMinor = 800, reviewState = "needs_review",
    )

    fun scan(state: String = "failed") =
        """{"id":"$SCAN","source":"camera","owner_sub":"$ME","visibility":"shared","state":"$state","receipt_ids":[],"version":2,
            "created_at":"2027-01-05T10:00:00Z","failure_code":"IMAGE_UNREADABLE"}""".trimIndent()

    fun scanRow(state: String = "failed") = ReceiptScanRow(
        id = SCAN, state = state, tripId = "trip", private = false, failureCode = "IMAGE_UNREADABLE", createdAtMs = 3_000, payload = scan(state),
    )

    const val VISIT = "019c0000-0000-7000-8000-000000000301"
    const val PLACE = "019c0000-0000-7000-8000-000000000302"
    const val OTHER_PLACE = "019c0000-0000-7000-8000-000000000303"
    const val CARD = "019c0000-0000-7000-8000-000000000304"

    private fun candidate(name: String, ko: String, catalogId: String?) =
        """{"name":{"original":"$name","ko":"$ko","ja":null},"category":"cafe","address":"波の町 1","geom":{"lat":30,"lng":150},"catalog_id":${quoted(catalogId)},"google_place_id":"g1","confidence":0.6}"""

    /** 좌표는 바다 위이고 가게 이름은 실제로 없다. 후보 가운데 하나는 Google에만 있다. */
    fun visit(version: Int = 2, state: String = "suggested", placeId: String? = null, placeName: String = "", candidates: Boolean = true) = """
        {"id":"$VISIT","place_id":${quoted(placeId)},"place_name":"$placeName","state":"$state","source":"photo","arrived_at":"2027-01-05T03:30:00Z","timezone":"Asia/Tokyo",
         "visited_on":"2027-01-05","area_code":"01000","visitors":["$ME"],
         "candidates":[${if (candidates) listOf(candidate("波カフェ", "파도 카페", PLACE), candidate("地図食堂", "지도 식당", null), candidate("鯨茶房", "고래 다방", OTHER_PLACE)).joinToString(",") else ""}],
         "ratings":[],"dishes":[],"media_count":2,"version":$version}
    """.trimIndent()

    fun visitRow(payload: String = visit(), placeId: String? = null, placeName: String = "") = VisitRow(
        id = VISIT, placeId = placeId, placeName = placeName, tripId = null, cardId = null, state = "suggested", source = "photo", arrivedAtMs = 1_000,
        visitedOn = "2027-01-05", areaCode = "01000", lat = null, lng = null, spentMinorJpy = null, payload = payload,
    )

    fun cardPlace(lat: Double? = null) = ReviewCardPlace(
        ApiJson.decodeFromString("""{"kind":"visit","id":"$CARD","title":"점심","category_ids":[],"version":4,"created_at":"2027-01-06T00:00:00Z"}"""),
        PlanCardRow(
            id = CARD, tripId = "trip", dayId = null, category = "meal", status = "planned", title = "바닷가 점심", startAt = "2027-01-10T15:30:00Z", startAtMs = 1, timezone = "Asia/Tokyo",
            sortOrder = 1.0, lat = lat, lng = lat, geofenceRadiusM = 150, bookingRef = null, payload = "{}",
        ),
    )

    private fun category(id: String, ko: String, ja: String, flow: String = "expense", archived: Boolean = false) =
        CategoryRow(id, null, id, ko, ja, flow, "variable", "tag", 0, archived, "{}")

    val categories = listOf(
        category(GROCERY, "장보기", "食料品"), category(LIVING, "생활용품", "日用品"), category(EATOUT, "외식", "外食"),
        category(TRANSPORT, "교통", "交通"), category(SALARY, "급여", "給与", flow = "income"),
    )

    private fun quoted(text: String?) = text?.let { "\"$it\"" } ?: "null"
}
