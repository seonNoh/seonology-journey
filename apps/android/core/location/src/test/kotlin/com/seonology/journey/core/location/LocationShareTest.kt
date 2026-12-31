package com.seonology.journey.core.location

import android.app.Application
import android.content.Context
import com.seonology.journey.core.sync.TripStore
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LocationShareTest {
    private val f = Fixtures()
    private val app = shadowOf(f.context as Application)
    private val prefs = f.context.getSharedPreferences("journey_share", Context.MODE_PRIVATE)
    private fun share() = LocationShare(f.context, ShareSettings(f.context), f.access)

    @After
    fun close() = f.db.close()

    @Test
    fun `권한이 있고 여행의 위치 공유가 켜져 있을 때만 시작한다`() {
        val share = share()
        assertFalse(share.start("trip-1", liveShareOn = false))
        f.access.fine = false
        assertFalse(share.start("trip-1", liveShareOn = true))
        assertNull(app.nextStartedService)
        assertFalse(share.on.value)

        f.access.fine = true
        assertTrue(share.start("trip-1", liveShareOn = true))
        val started = app.nextStartedService
        assertEquals(LocationShareService::class.java.name, started.component?.className)
        assertEquals("trip-1", started.getStringExtra(LocationShareService.EXTRA_TRIP))
        assertTrue(share.on.value)
        assertTrue(prefs.getBoolean("on", false))
    }

    @Test
    fun `앞서 켜 둔 공유만 앱을 열 때 이어진다`() {
        assertFalse(share().resume("trip-1", liveShareOn = true))
        prefs.edit().putBoolean("on", true).commit() // 1.15.1에서 켠 상태로 업데이트
        assertTrue(share().resume("trip-1", liveShareOn = true))
    }

    @Test
    fun `다른 여행을 보면 끄고, 같은 여행을 다시 고르면 유지한다`() {
        val share = share()
        share.start("trip-1", liveShareOn = true)
        share.onTripSelected("trip-1")
        assertTrue(share.on.value)
        share.onTripSelected("trip-2")
        assertFalse(share.on.value)
        assertFalse(prefs.getBoolean("on", true))
        assertEquals(LocationShareService::class.java.name, app.nextStoppedService.component?.className)
    }

    @Test
    fun `배터리 값이 없거나 범위를 벗어나면 보내지 않는다`() {
        fun battery(value: Int?) = presence(35.0, 135.0, 12f, 0, value).batteryPct
        assertEquals(80, battery(80))
        assertEquals(0, battery(0))
        assertNull(battery(null))
        assertNull(battery(Int.MIN_VALUE))
        assertNull(battery(101))
    }

    @Test
    fun `초가 0인 시각도 초까지 적어 보낸다`() {
        assertEquals("1970-01-01T00:00:00Z", presence(35.0, 135.0, 12f, 0, null).recordedAt)
    }

    @Test
    fun `여행의 위치 공유 값을 읽고, 읽을 수 없으면 꺼진 것으로 본다`() = runBlocking {
        suspend fun saved(json: String): Boolean {
            TripStore(f.db.trips()).put("trip-1", Json.parseToJsonElement(json).jsonObject)
            return f.db.trips().observe("trip-1").first()!!.liveShareOn
        }
        assertTrue(saved(Fixtures.tripJson(share = true)))
        assertFalse(saved(Fixtures.tripJson(share = false)))
        assertFalse(saved("""{"title":"일부만 있는 자료"}"""))
    }
}
