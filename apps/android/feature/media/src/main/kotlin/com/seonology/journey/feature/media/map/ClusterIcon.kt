package com.seonology.journey.feature.media.map

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Path
import android.graphics.Rect
import android.graphics.RectF
import androidx.compose.ui.graphics.toArgb
import androidx.core.content.ContextCompat
import androidx.core.graphics.createBitmap
import androidx.core.graphics.withClip
import com.google.android.gms.maps.model.BitmapDescriptor
import com.google.android.gms.maps.model.BitmapDescriptorFactory
import com.seonology.journey.core.designsystem.JourneyColors
import com.seonology.journey.core.designsystem.JourneyIcons

/** 지도의 묶음 그림. 대표 사진의 오른쪽 위에 장수를 적는다. 크기는 dp이다. */
internal object ClusterIcon {
    const val THUMB_PIXELS = 192
    private const val PHOTO = 48
    private const val BADGE = 20
    private const val BORDER = 2
    private const val RADIUS = 12f

    /** 지도가 뜬 뒤에만 부를 수 있다. */
    fun draw(context: Context, density: Float, colors: JourneyColors, thumb: Bitmap?, count: Int, picked: Boolean): BitmapDescriptor =
        BitmapDescriptorFactory.fromBitmap(bitmap(context, density, colors, thumb, count, picked))

    fun bitmap(context: Context, density: Float, colors: JourneyColors, thumb: Bitmap?, count: Int, picked: Boolean): Bitmap {
        val inset = BADGE / 2 * density
        val size = PHOTO * density
        val whole = (size + inset * 2).toInt()
        val result = createBitmap(whole, whole)
        val canvas = Canvas(result)
        val paint = Paint(Paint.ANTI_ALIAS_FLAG or Paint.FILTER_BITMAP_FLAG)
        val frame = RectF(inset, inset, inset + size, inset + size)
        canvas.drawRoundRect(frame, RADIUS * density, RADIUS * density, paint.apply { color = (if (picked) colors.brand else colors.bg).toArgb() })
        val photo = RectF(frame).apply { inset(BORDER * density, BORDER * density) }
        val corner = (RADIUS - BORDER) * density
        canvas.drawRoundRect(photo, corner, corner, paint.apply { color = colors.bgSoft.toArgb() })
        if (thumb != null) {
            canvas.withClip(Path().apply { addRoundRect(photo, corner, corner, Path.Direction.CW) }) {
                drawBitmap(thumb, square(thumb.width, thumb.height), photo, paint)
            }
        } else {
            val half = 12 * density
            ContextCompat.getDrawable(context, JourneyIcons.Image)?.mutate()?.run {
                setTint(colors.iconSoft.toArgb())
                setBounds((photo.centerX() - half).toInt(), (photo.centerY() - half).toInt(), (photo.centerX() + half).toInt(), (photo.centerY() + half).toInt())
                draw(canvas)
            }
        }
        if (count > 1) badge(canvas, paint, density, colors, whole.toFloat(), count)
        return result
    }

    private fun badge(canvas: Canvas, paint: Paint, density: Float, colors: JourneyColors, whole: Float, count: Int) {
        val text = label(count)
        paint.textSize = 12 * density
        paint.isFakeBoldText = true
        val height = BADGE * density
        val width = maxOf(height, paint.measureText(text) + 12 * density)
        val box = RectF(whole - width, 0f, whole, height)
        canvas.drawRoundRect(box, height / 2, height / 2, paint.apply { color = colors.text.toArgb() })
        paint.color = colors.bg.toArgb()
        paint.textAlign = Paint.Align.CENTER
        canvas.drawText(text, box.centerX(), box.centerY() - (paint.ascent() + paint.descent()) / 2, paint)
    }

    /** 칸이 사진을 가리지 않게 줄인다. */
    fun label(count: Int): String = if (count > 999) "999+" else count.toString()

    private fun square(width: Int, height: Int): Rect {
        val side = minOf(width, height)
        val left = (width - side) / 2
        val top = (height - side) / 2
        return Rect(left, top, left + side, top + side)
    }
}
