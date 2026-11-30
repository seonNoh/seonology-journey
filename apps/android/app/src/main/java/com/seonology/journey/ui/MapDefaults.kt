package com.seonology.journey.ui

import com.google.android.gms.maps.model.LatLng

/**
 * 좌표가 있는 카드도 현재 위치도 없을 때 지도가 보여 줄 기본 위치다.
 * 北海道札幌市中央区南六条西十三丁目4番32号 (국토지리원 주소 검색 결과)
 */
object MapDefaults {
    val Center = LatLng(43.051487, 141.338181)
}
