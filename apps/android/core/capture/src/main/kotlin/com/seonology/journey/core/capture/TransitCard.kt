package com.seonology.journey.core.capture

import android.nfc.Tag
import android.nfc.tech.NfcF
import java.io.IOException
import java.time.LocalDate

enum class TransitKind { RIDE, BUS, PURCHASE, CHARGE }

data class StationCode(val region: Int, val line: Int, val station: Int)

/** 카드에 남은 기록 한 줄. 금액은 들어 있지 않고 처리 뒤의 잔액만 있다. */
data class TransitRecord(val serial: Int, val date: LocalDate, val process: Int, val balance: Int, val from: StationCode?, val to: StationCode?)

data class TransitUse(val record: TransitRecord, val kind: TransitKind, val amount: Int)

/** Suica 계열 교통카드의 이용 기록. 인증이 필요 없는 영역만 읽는다. */
object TransitCard {
    private const val BLOCK = 16
    private val bus = setOf(0x0D, 0x0F, 0x23)
    private val purchase = setOf(0x46, 0x4B, 0xC6, 0xCB)

    fun parse(block: ByteArray): TransitRecord? {
        require(block.size == BLOCK) { "한 줄은 16바이트: ${block.size}" }
        fun u(i: Int) = block[i].toInt() and 0xFF
        val packed = u(4) shl 8 or u(5)
        if (packed == 0) return null // 빈 줄
        val process = u(1)
        val region = u(15)
        val rail = process !in bus && process !in purchase
        return TransitRecord(
            serial = u(13) shl 8 or u(14),
            date = LocalDate.of(2000 + (packed shr 9), packed shr 5 and 0xF, packed and 0x1F),
            process = process,
            balance = u(10) or (u(11) shl 8),
            from = StationCode(region shr 6 and 0x3, u(6), u(7)).takeIf { rail && (it.line or it.station) != 0 },
            to = StationCode(region shr 4 and 0x3, u(8), u(9)).takeIf { rail && (it.line or it.station) != 0 },
        )
    }

    /** 바로 앞 기록의 잔액과 비교해 금액을 구한다. 가장 오래된 1건은 비교할 기록이 없어 뺀다. */
    fun uses(newestFirst: List<TransitRecord>): List<TransitUse> = newestFirst.zipWithNext { current, previous ->
        val change = current.balance - previous.balance
        val kind = when {
            change > 0 -> TransitKind.CHARGE
            current.process in bus -> TransitKind.BUS
            current.process in purchase -> TransitKind.PURCHASE
            else -> TransitKind.RIDE
        }
        TransitUse(current, kind, kotlin.math.abs(change))
    }.filter { it.amount != 0 }

    data class Reading(val idm: ByteArray, val records: List<TransitRecord>)

    /** 카드를 대고 있는 동안 백그라운드 스레드에서 부른다. */
    fun read(tag: Tag): Reading {
        val card = NfcF.get(tag) ?: throw IOException("FeliCa 카드가 아님")
        card.use {
            it.connect()
            // 시스템 코드 0x0003을 지정해 교통카드 영역의 IDm을 받는다.
            val found = it.transceive(byteArrayOf(6, 0x00, 0x00, 0x03, 0x00, 0x00))
            if (found.size < 10) throw IOException("교통카드가 아님")
            val idm = found.copyOfRange(2, 10)
            val blocks = readBlocks(it, idm, 0) + readBlocks(it, idm, 10)
            return Reading(idm, blocks.mapNotNull(::parse))
        }
    }

    private fun readBlocks(card: NfcF, idm: ByteArray, from: Int): List<ByteArray> {
        val list = (from until from + 10).flatMap { listOf(0x80.toByte(), it.toByte()) }.toByteArray()
        val command = byteArrayOf(0x06) + idm + byteArrayOf(1, 0x0F, 0x09, 10) + list
        val reply = card.transceive(byteArrayOf((command.size + 1).toByte()) + command)
        if (reply.size < 13 + 10 * BLOCK || reply[10].toInt() != 0) throw IOException("이용 기록을 읽지 못함")
        return List(10) { reply.copyOfRange(13 + it * BLOCK, 13 + (it + 1) * BLOCK) }
    }
}
