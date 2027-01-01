package com.seonology.journey.core.sync

import com.seonology.journey.core.database.FxRateDao
import com.seonology.journey.core.model.LedgerCalc
import com.seonology.journey.core.model.Money
import java.math.BigDecimal
import javax.inject.Inject

/**
 * 저장해 둔 환율로 외화 금액의 엔 추정액을 구한다. 확정액은 서버가 계산한다.
 * 서버가 엔을 기준으로 준 환율(`base=JPY`)이 없으면 반대 방향(`quote=JPY`)의 환율을 쓴다.
 */
class JpyConverter @Inject constructor(private val rates: FxRateDao) {
    /** [on]은 거래한 날(`2027-01-05`), [feeBps]는 카드의 해외 수수료이다. 받아 둔 환율이 없으면 null이다. */
    suspend fun toJpy(money: Money, on: String, feeBps: Int = 0): Long? {
        if (money.currency == Money.JPY) return money.minor
        val digits = Money.exponent(money.currency)
        rates.find(Money.JPY, money.currency, on)?.let { return LedgerCalc.convertToJpyInverse(money.minor, digits, BigDecimal(it.rate), feeBps) }
        return rates.find(money.currency, Money.JPY, on)?.let { LedgerCalc.convertToJpy(money.minor, digits, BigDecimal(it.rate), feeBps) }
    }
}
