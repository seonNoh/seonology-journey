package com.seonology.journey.feature.ledger

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import com.seonology.journey.core.database.AccountRow
import com.seonology.journey.core.database.CategoryRow
import com.seonology.journey.core.database.HouseholdSettingsRow
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.network.ApiJson
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put

/** 저장된 JSON을 읽는다. 형식이 어긋난 항목 하나 때문에 화면 전체가 멈추지 않도록 null로 돌려준다. */
internal inline fun <reified T> decode(payload: String): T? = runCatching { ApiJson.decodeFromString<T>(payload) }.getOrNull()

internal fun json(payload: String?): JsonObject =
    payload?.let { runCatching { ApiJson.parseToJsonElement(it).jsonObject }.getOrNull() } ?: JsonObject(emptyMap())

internal fun JsonObject.string(key: String): String? = (this[key] as? JsonPrimitive)?.contentOrNull
internal fun text(value: String?): JsonElement = value?.trim()?.takeIf { it.isNotEmpty() }?.let { JsonPrimitive(it) } ?: JsonNull
internal fun moneyJson(minor: Long, currency: String): JsonObject = buildJsonObject { put("minor", minor); put("currency", currency) }

/** 거래의 번호를 이름으로 바꾸는 데 쓰는 자료 */
@Immutable
data class LedgerBook(
    /** 내 식별자. 설정을 받기 전에는 null이다. */
    val me: String? = null,
    val categories: List<CategoryRow> = emptyList(),
    val accounts: List<AccountRow> = emptyList(),
    val household: HouseholdSettingsRow? = null,
    val trips: List<TripRow> = emptyList(),
) {
    private val categoryById = categories.associateBy { it.id }
    private val accountById = accounts.associateBy { it.id }

    val startDay: Int = household?.monthStartDay ?: 1

    /** 두 사람의 분담 비율. 1만분의 1 단위 */
    val shareBps: Map<String, Int> = (json(household?.payload)["share_bps"] as? JsonObject).orEmpty()
        .mapNotNull { (sub, bps) -> (bps as? JsonPrimitive)?.intOrNull?.let { sub to it } }.toMap()

    /** 상대의 식별자는 가구 설정의 분담 비율에만 있다. */
    val partner: String? = shareBps.keys.find { me != null && it != me }

    fun category(id: String?): CategoryRow? = id?.let(categoryById::get)
    fun account(id: String?): AccountRow? = id?.let(accountById::get)
    fun trip(id: String?): TripRow? = id?.let { wanted -> trips.find { it.id == wanted } }

    /** 새 거래에 고를 수 있는 계정. 닫은 계정과 상대가 잔액만 공개한 계정은 뺀다. */
    val payable: List<AccountRow> = accounts.filter { it.closedAt == null && (it.visibility == "shared" || it.ownerSub == me) }

    /** 상위 분류를 고르면 하위 분류의 금액도 센다. */
    fun family(categoryId: String): Set<String> = categories.filter { it.parentId == categoryId }.mapTo(mutableSetOf(categoryId)) { it.id }

    /** 상위 분류 바로 아래에 하위 분류를 둔 순서. 보관한 분류는 [keep]일 때만 넣는다. */
    fun choices(flows: Set<String>, keep: String? = null): List<CategoryRow> {
        val usable = categories.filter { it.flow in flows && (!it.archived || it.id == keep) }
        val ids = usable.map { it.id }.toSet()
        return usable.filter { it.parentId !in ids }.flatMap { root -> listOf(root) + usable.filter { it.parentId == root.id } }
    }
}

internal val SPENDING_FLOWS = setOf("expense", "non_consumption")

@Composable
internal fun isJapanese(): Boolean = LocalConfiguration.current.locales[0].language == "ja"

@Composable
internal fun LedgerBook.categoryName(id: String?): String =
    category(id)?.let { if (isJapanese()) it.nameJa else it.nameKo } ?: stringResource(R.string.ledger_no_category)

/** 상대가 비공개로 둔 계정은 휴대폰에 오지 않으므로 「개인 계정」으로 쓴다. */
@Composable
internal fun LedgerBook.accountName(id: String?): String = account(id)?.name ?: stringResource(R.string.ledger_private_account)

/** 식별자가 없으면 공동이다. */
@Composable
internal fun LedgerBook.personName(sub: String?): String = stringResource(
    when (sub) {
        null -> R.string.ledger_shared
        me -> R.string.ledger_me
        else -> R.string.ledger_partner
    },
)

/** 서버의 분류 아이콘(Lucide)을 앱에 있는 그림으로 바꾼다. */
internal fun LedgerBook.categoryIcon(id: String?): Int = when (category(id)?.icon) {
    "utensils", "shopping-basket", "wine" -> JourneyIcons.Food
    "house", "wrench", "lightbulb", "sofa" -> JourneyIcons.Today
    "train-front" -> JourneyIcons.Train
    "car" -> JourneyIcons.Car
    "smartphone" -> JourneyIcons.Phone
    "plane" -> JourneyIcons.Plane
    "bed-double" -> JourneyIcons.Bed
    "ticket", "clapperboard" -> JourneyIcons.Ticket
    "luggage" -> JourneyIcons.Trips
    "heart-pulse" -> JourneyIcons.Heart
    "repeat" -> JourneyIcons.Refresh
    "users" -> JourneyIcons.Users
    "gift" -> JourneyIcons.Star
    "wallet", "coins", "banknote", "hand-coins", "briefcase-business", "sparkles", "trending-up" -> JourneyIcons.Ledger
    "percent" -> JourneyIcons.Household
    "landmark", "shield", "graduation-cap" -> JourneyIcons.Document
    else -> JourneyIcons.Receipt
}

internal fun accountIcon(kind: String?): Int = when (kind) {
    "transit_card" -> JourneyIcons.Train
    "e_money" -> JourneyIcons.Phone
    "points" -> JourneyIcons.Star
    "investment" -> JourneyIcons.Household
    "loan", "receivable" -> JourneyIcons.Document
    else -> JourneyIcons.Ledger
}
