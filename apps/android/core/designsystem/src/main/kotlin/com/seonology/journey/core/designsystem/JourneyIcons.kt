package com.seonology.journey.core.designsystem

import androidx.annotation.DrawableRes
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.VectorPath
import androidx.compose.ui.res.vectorResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/** Lucide 1.96.0을 벡터 자원으로 옮긴 아이콘. 이름은 쓰임이고 파일 이름은 Lucide의 이름이다. */
object JourneyIcons {
    @DrawableRes val Today: Int = R.drawable.ic_lucide_house
    @DrawableRes val Trips: Int = R.drawable.ic_lucide_luggage
    @DrawableRes val Photos: Int = R.drawable.ic_lucide_images
    @DrawableRes val Places: Int = R.drawable.ic_lucide_map_pin
    @DrawableRes val Ledger: Int = R.drawable.ic_lucide_wallet
    @DrawableRes val Household: Int = R.drawable.ic_lucide_chart_pie
    @DrawableRes val Settings: Int = R.drawable.ic_lucide_settings
    @DrawableRes val Map: Int = R.drawable.ic_lucide_map
    @DrawableRes val Image: Int = R.drawable.ic_lucide_image
    @DrawableRes val Video: Int = R.drawable.ic_lucide_video
    @DrawableRes val Camera: Int = R.drawable.ic_lucide_camera
    @DrawableRes val Plus: Int = R.drawable.ic_lucide_plus
    @DrawableRes val Calendar: Int = R.drawable.ic_lucide_calendar
    @DrawableRes val Train: Int = R.drawable.ic_lucide_train_front
    @DrawableRes val Bus: Int = R.drawable.ic_lucide_bus
    @DrawableRes val Car: Int = R.drawable.ic_lucide_car
    @DrawableRes val Plane: Int = R.drawable.ic_lucide_plane
    @DrawableRes val Walk: Int = R.drawable.ic_lucide_footprints
    @DrawableRes val Bed: Int = R.drawable.ic_lucide_bed
    @DrawableRes val Food: Int = R.drawable.ic_lucide_utensils
    @DrawableRes val Ticket: Int = R.drawable.ic_lucide_ticket
    @DrawableRes val Receipt: Int = R.drawable.ic_lucide_receipt_text
    @DrawableRes val Bookmark: Int = R.drawable.ic_lucide_bookmark
    @DrawableRes val Star: Int = R.drawable.ic_lucide_star
    @DrawableRes val Heart: Int = R.drawable.ic_lucide_heart
    @DrawableRes val HeartFilled: Int = R.drawable.ic_lucide_heart_filled
    @DrawableRes val Search: Int = R.drawable.ic_lucide_search
    @DrawableRes val Filter: Int = R.drawable.ic_lucide_funnel
    @DrawableRes val Close: Int = R.drawable.ic_lucide_x
    @DrawableRes val Check: Int = R.drawable.ic_lucide_check
    @DrawableRes val CheckCircle: Int = R.drawable.ic_lucide_circle_check
    @DrawableRes val ArrowBack: Int = R.drawable.ic_lucide_arrow_left
    @DrawableRes val ArrowForward: Int = R.drawable.ic_lucide_arrow_right
    @DrawableRes val ChevronLeft: Int = R.drawable.ic_lucide_chevron_left
    @DrawableRes val ChevronRight: Int = R.drawable.ic_lucide_chevron_right
    @DrawableRes val ChevronDown: Int = R.drawable.ic_lucide_chevron_down
    @DrawableRes val ChevronUp: Int = R.drawable.ic_lucide_chevron_up
    @DrawableRes val Edit: Int = R.drawable.ic_lucide_square_pen
    @DrawableRes val Trash: Int = R.drawable.ic_lucide_trash_2
    @DrawableRes val Undo: Int = R.drawable.ic_lucide_undo_2
    @DrawableRes val Play: Int = R.drawable.ic_lucide_play
    @DrawableRes val PlayFilled: Int = R.drawable.ic_lucide_play_filled
    @DrawableRes val Pause: Int = R.drawable.ic_lucide_pause
    @DrawableRes val Navigation: Int = R.drawable.ic_lucide_navigation
    @DrawableRes val Locate: Int = R.drawable.ic_lucide_locate_fixed
    @DrawableRes val ExternalLink: Int = R.drawable.ic_lucide_external_link
    @DrawableRes val Document: Int = R.drawable.ic_lucide_file_text
    @DrawableRes val Upload: Int = R.drawable.ic_lucide_upload
    @DrawableRes val Download: Int = R.drawable.ic_lucide_download
    @DrawableRes val Share: Int = R.drawable.ic_lucide_share_2
    @DrawableRes val Copy: Int = R.drawable.ic_lucide_copy
    @DrawableRes val Refresh: Int = R.drawable.ic_lucide_refresh_cw
    @DrawableRes val WifiOff: Int = R.drawable.ic_lucide_wifi_off
    @DrawableRes val CloudOff: Int = R.drawable.ic_lucide_cloud_off
    @DrawableRes val CloudUpload: Int = R.drawable.ic_lucide_cloud_upload
    @DrawableRes val Warning: Int = R.drawable.ic_lucide_triangle_alert
    @DrawableRes val Info: Int = R.drawable.ic_lucide_info
    @DrawableRes val Clock: Int = R.drawable.ic_lucide_clock
    @DrawableRes val Phone: Int = R.drawable.ic_lucide_phone
    @DrawableRes val Bell: Int = R.drawable.ic_lucide_bell
    @DrawableRes val More: Int = R.drawable.ic_lucide_ellipsis_vertical
    @DrawableRes val DragHandle: Int = R.drawable.ic_lucide_grip_vertical
    @DrawableRes val Lock: Int = R.drawable.ic_lucide_lock
    @DrawableRes val Eye: Int = R.drawable.ic_lucide_eye
    @DrawableRes val EyeOff: Int = R.drawable.ic_lucide_eye_off
    @DrawableRes val Folder: Int = R.drawable.ic_lucide_folder
    @DrawableRes val List: Int = R.drawable.ic_lucide_list
    @DrawableRes val Checklist: Int = R.drawable.ic_lucide_list_checks
    @DrawableRes val User: Int = R.drawable.ic_lucide_user
    @DrawableRes val Users: Int = R.drawable.ic_lucide_users
    @DrawableRes val Login: Int = R.drawable.ic_lucide_log_in
    @DrawableRes val Logout: Int = R.drawable.ic_lucide_log_out
    @DrawableRes val Sun: Int = R.drawable.ic_lucide_sun
    @DrawableRes val Moon: Int = R.drawable.ic_lucide_moon
    @DrawableRes val Language: Int = R.drawable.ic_lucide_languages
}

/**
 * 크기는 16, 20, 24를 쓴다. 선 굵기는 24에서 2, 20에서 1.75, 16에서 1.5이다.
 * 옆에 같은 뜻의 글자가 있으면 [contentDescription]에 null을 넣는다.
 */
@Composable
fun JourneyIcon(
    @DrawableRes icon: Int,
    contentDescription: String?,
    modifier: Modifier = Modifier,
    size: Dp = 24.dp,
    tint: Color = LocalContentColor.current,
) {
    val base = ImageVector.vectorResource(icon)
    val vector = remember(base, size) { base.withStroke(strokeFor(size)) }
    Icon(vector, contentDescription, modifier.size(size), tint)
}

internal fun strokeFor(size: Dp): Float = when {
    size < 18.dp -> 1.5f
    size < 22.dp -> 1.75f
    else -> 2f
}

/** 선 굵기만 바꾼 사본. Lucide가 아닌 그림(묶음이 있거나 선이 없는 그림)은 그대로 둔다. */
internal fun ImageVector.withStroke(width: Float): ImageVector {
    val paths = root.map { it as? VectorPath ?: return this }
    if (paths.all { it.stroke == null || it.strokeLineWidth == width }) return this
    val builder = ImageVector.Builder(
        name = name,
        defaultWidth = defaultWidth,
        defaultHeight = defaultHeight,
        viewportWidth = viewportWidth,
        viewportHeight = viewportHeight,
    )
    paths.forEach {
        builder.addPath(
            pathData = it.pathData,
            pathFillType = it.pathFillType,
            fill = it.fill,
            fillAlpha = it.fillAlpha,
            stroke = it.stroke,
            strokeAlpha = it.strokeAlpha,
            strokeLineWidth = if (it.stroke == null) it.strokeLineWidth else width,
            strokeLineCap = it.strokeLineCap,
            strokeLineJoin = it.strokeLineJoin,
            strokeLineMiter = it.strokeLineMiter,
        )
    }
    return builder.build()
}
