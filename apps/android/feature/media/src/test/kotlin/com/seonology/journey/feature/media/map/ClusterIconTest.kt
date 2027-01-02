package com.seonology.journey.feature.media.map

import android.graphics.Bitmap
import android.graphics.Color
import androidx.compose.ui.graphics.toArgb
import androidx.core.graphics.createBitmap
import com.seonology.journey.core.designsystem.LightColors
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class ClusterIconTest {
    private val thumb = createBitmap(40, 20).apply { eraseColor(Color.RED) }

    private fun draw(count: Int, picked: Boolean = false, image: Bitmap? = thumb) =
        ClusterIcon.bitmap(RuntimeEnvironment.getApplication(), 1f, LightColors, image, count, picked)

    @Test
    fun `대표 사진을 가운데에 그리고 고르면 테두리의 색을 바꾼다`() {
        val icon = draw(1)
        assertEquals(68, icon.width)
        assertEquals(Color.RED, icon.getPixel(34, 34))
        assertEquals(LightColors.bg.toArgb(), icon.getPixel(10, 34))
        assertEquals(LightColors.brand.toArgb(), draw(1, picked = true).getPixel(10, 34))
        assertEquals(LightColors.bgSoft.toArgb(), draw(1, image = null).getPixel(14, 34))
    }

    @Test
    fun `두 장부터 장수를 적고 네 자리는 줄인다`() {
        assertEquals(0, draw(1).getPixel(58, 2))
        assertNotEquals(0, draw(2).getPixel(58, 2))
        assertEquals(listOf("2", "999", "999+"), listOf(2, 999, 1_000).map(ClusterIcon::label))
    }
}
