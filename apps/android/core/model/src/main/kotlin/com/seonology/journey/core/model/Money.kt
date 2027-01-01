package com.seonology.journey.core.model

/** 금액은 통화의 최소 단위 정수로만 다룬다. 1,234엔은 1234, 12.34달러도 1234이다. */
data class Money(val minor: Long, val currency: String) {
    init {
        require(currency.length == 3) { "통화 코드: $currency" }
    }

    operator fun plus(other: Money): Money {
        requireSame(other)
        return copy(minor = Math.addExact(minor, other.minor))
    }

    operator fun minus(other: Money): Money {
        requireSame(other)
        return copy(minor = Math.subtractExact(minor, other.minor))
    }

    operator fun unaryMinus(): Money = copy(minor = Math.negateExact(minor))

    /** 로그와 오류 보고에 금액이 남지 않게 가린다. 화면에는 `:core:designsystem`의 `format()`을 쓴다. */
    override fun toString() = "Money(***, $currency)"

    private fun requireSame(other: Money) = require(currency == other.currency) { "통화가 다름: $currency, ${other.currency}" }

    companion object {
        const val JPY = "JPY"

        /** 표에 없는 통화는 서버의 `currencies`에서 받는다. */
        fun exponent(currency: String): Int = if (currency in setOf("JPY", "KRW", "VND")) 0 else 2
    }
}
