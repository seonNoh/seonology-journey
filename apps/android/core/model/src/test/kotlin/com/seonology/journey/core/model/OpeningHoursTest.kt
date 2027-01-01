package com.seonology.journey.core.model

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test
import java.time.LocalDateTime

/** 서버의 `hours_test.go`와 같은 예시를 쓴다. 2027-01-04는 월요일이다. */
class OpeningHoursTest {
    private fun check(hours: String, at: String, expected: Boolean?) =
        assertEquals(expected, OpeningHours.isOpen(hours, LocalDateTime.parse(at.replace(' ', 'T'))), "$hours $at")

    @Test
    fun `요일과 시각`() {
        check("Mo-Fr 09:00-17:00", "2027-01-04 10:00", true)
        check("Mo-Fr 09:00-17:00", "2027-01-04 17:00", false)
        check("Mo-Fr 09:00-17:00", "2027-01-03 10:00", false)
        check("Fr-Mo 10:00-19:00", "2027-01-03 12:00", true)
        check("mo-fr 9:00–17:00", "2027-01-04 10:00", true)
        check("11:00-14:00,17:00-22:00", "2027-01-04 15:00", false)
        check("11:00-14:00, 17:00-22:00", "2027-01-04 18:00", true)
        check("Mo-Fr 09:00-12:00, Sa 10:00-15:00", "2027-01-09 14:00", true)
        check("Mo-Fr 09:00-12:00, Sa 10:00-15:00", "2027-01-04 14:00", false)
        check("24/7", "2027-01-04 03:00", true)
    }

    @Test
    fun `쉬는 날과 몇 번째 요일`() {
        check("Mo-Su 10:00-19:00; We off", "2027-01-06 12:00", false)
        check("10:00-19:00; Tu[1,3] off", "2027-01-05 12:00", false)
        check("10:00-19:00; Tu[1,3] off", "2027-01-12 12:00", true)
        check("10:00-19:00; Tu[1-3] off", "2027-01-12 12:00", false)
        check("10:00-19:00; Su[-1] off", "2027-01-31 12:00", false)
        check("10:00-19:00; Su[-1] off", "2027-01-24 12:00", true)
    }

    @Test
    fun `자정을 넘기는 영업`() {
        check("18:00-26:00", "2027-01-05 01:00", true)
        check("18:00-26:00", "2027-01-05 02:00", false)
        check("Mo 22:00-02:00", "2027-01-05 01:30", true)
        check("Mo 22:00-02:00", "2027-01-04 01:30", false)
    }

    @Test
    fun `달과 날짜`() {
        check("Apr-Oct 09:00-18:00; Nov-Mar 10:00-16:00", "2027-01-04 17:00", false)
        check("Apr-Oct: Mo-Su 09:00-18:00", "2027-05-04 17:00", true)
        check("09:00-17:00; Dec 29-Jan 03 off", "2027-01-02 10:00", false)
        check("09:00-17:00; Dec 29-Jan 03 off", "2027-01-04 10:00", true)
        check("09:00-17:00; Jan 1 off", "2027-01-01 10:00", false)
        check("Mar 10:00-17:00", "2027-03-20 11:00", true)
    }

    @Test
    fun `마감이 정해지지 않은 곳은 시작한 뒤에 모르는 것으로 본다`() {
        check("17:00+", "2027-01-04 12:00", false)
        check("17:00+", "2027-01-04 19:00", null)
        check("17:00+", "2027-01-05 04:59", null)
        check("17:00+", "2027-01-05 05:00", false)
        check("17:00-22:00+", "2027-01-04 23:00", null)
    }

    @Test
    fun `공휴일의 영업시간이 따로 있으면 닫혔다고 단정하지 않는다`() {
        check("Mo-Fr,PH 09:00-17:00; PH off", "2027-01-04 10:00", true)
        check("Mo-Fr 09:00-17:00; PH 10:00-15:00", "2027-01-09 12:00", null)
        check("Mo-Fr 09:00-17:00; PH off", "2027-01-09 12:00", false)
    }

    @Test
    fun `읽을 수 없는 형식은 모르는 것으로 본다`() {
        val at = LocalDateTime.parse("2027-01-04T10:00")
        assertNull(OpeningHours.isOpen(null, at))
        for (hours in listOf(
            "", ";", "약 10시부터", "sunrise-sunset", "Mo-Fr 09:00-17:00 \"예약\"", "2026 Mo 09:00-10:00", "week 1-10 09:00-10:00", "Mo-Fr 10:00", "09:00-25:70",
            "09:00-17:00 || \"전화\"", "PH -1 day off", "Mo[6] off", "99:00-100:00", "10:00-12:00 off", "월-금 09:00-18:00", "Mo-Fr 09:00-", "Jan 1-",
        )) {
            assertNull(OpeningHours.isOpen(hours, at), hours)
        }
    }
}
