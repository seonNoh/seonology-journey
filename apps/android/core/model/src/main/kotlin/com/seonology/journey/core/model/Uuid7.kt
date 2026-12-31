package com.seonology.journey.core.model

import java.security.SecureRandom
import java.util.UUID

/** 만든 순서대로 정렬되는 UUIDv7. 인터넷이 없어도 휴대폰에서 바로 만든다. */
object Uuid7 {
    private val random = SecureRandom()
    private var last = 0L
    private var counter = 0

    @Synchronized
    fun next(now: Long = System.currentTimeMillis()): String {
        var ms = maxOf(now, last)
        counter = if (ms == last) counter + 1 else random.nextInt(0x400)
        if (counter > 0xFFF) {
            ms += 1
            counter = 0
        }
        last = ms
        val high = (ms shl 16) or 0x7000L or counter.toLong()
        val low = (random.nextLong() and 0x3FFF_FFFF_FFFF_FFFFL) or Long.MIN_VALUE
        return UUID(high, low).toString()
    }
}
