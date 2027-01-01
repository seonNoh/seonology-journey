package com.seonology.journey.feature.places.visited

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.double
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.math.cos

/** 평면 좌표의 사각형. 아래로 갈수록 y가 크다. */
data class AreaBounds(val left: Float, val top: Float, val right: Float, val bottom: Float) {
    val width: Float get() = right - left
    val height: Float get() = bottom - top
}

/** 시·군·구 하나의 경계. [rings]는 x와 y를 번갈아 담은 닫힌 선이며, 안쪽의 구멍도 들어 있다. */
class AreaShape(val code: String, val name: String, val prefecture: String, val rings: List<FloatArray>) {
    val bounds: AreaBounds = boundsOf(rings)

    /** 짝수·홀수 규칙으로 판정하므로 구멍은 밖이다. */
    fun contains(x: Float, y: Float): Boolean {
        if (x < bounds.left || x > bounds.right || y < bounds.top || y > bounds.bottom) return false
        var inside = false
        for (ring in rings) {
            var j = ring.size - 2
            for (i in ring.indices step 2) {
                val (xi, yi) = ring[i] to ring[i + 1]
                val (xj, yj) = ring[j] to ring[j + 1]
                if ((yi > y) != (yj > y) && x < (xj - xi) * (y - yi) / (yj - yi) + xi) inside = !inside
                j = i
            }
        }
        return inside
    }
}

/** 경계 파일 하나. 일본은 도도부현마다, 한국은 전국이 한 파일이다. */
class AreaMap(val shapes: List<AreaShape>) {
    val bounds: AreaBounds = boundsOf(shapes.flatMap { it.rings })

    /** 처음에 화면에 맞추는 범위. 도쿄는 1,000km 떨어진 섬까지 넣으면 시가지를 알아볼 수 없어 섬을 뺀다. */
    val focus: AreaBounds = boundsOf(shapes.filter { it.code !in TOKYO_ISLANDS }.ifEmpty { shapes }.flatMap { it.rings })

    fun at(x: Float, y: Float): AreaShape? = shapes.find { it.contains(x, y) }

    companion object {
        /** 소속이 정해지지 않은 땅(所属未定地). 누를 수 없고 다녀온 지역의 수에도 넣지 않는다. */
        val UNASSIGNED = setOf("12000", "13000", "23000", "30000", "40000", "46000", "47000")

        /** 오시마에서 오가사와라까지의 섬 */
        private val TOKYO_ISLANDS = "13361".."13421"

        /**
         * TopoJSON을 읽는다. 경계선(arc)은 이웃한 지역이 함께 쓰며, 정수의 차이로 적혀 있다.
         * 좁은 지역이므로 경도에 가운데 위도의 코사인을 곱한 평면 좌표로 바꾼다. 형식이 다르면 예외가 난다.
         */
        fun parse(text: String): AreaMap {
            val root = Json.parseToJsonElement(text).jsonObject
            require((root["type"] as? JsonPrimitive)?.contentOrNull == "Topology") { "TopoJSON이 아닙니다" }
            val transform = root.getValue("transform").jsonObject
            val (scaleX, scaleY) = transform.pair("scale")
            val (_, originY) = transform.pair("translate")
            val lines = root.getValue("arcs").jsonArray.map { it.jsonArray.cumulative() }
            val middle = lines.flatMap { line -> line.filterIndexed { index, _ -> index % 2 == 1 } }.let { ((it.minOrNull() ?: 0) + (it.maxOrNull() ?: 0)) / 2.0 }
            val stretch = scaleX * cos(Math.toRadians(originY + middle * scaleY))
            // 원점을 빼고 계산해야 Float로도 경계가 어긋나지 않는다
            val arcs = lines.map { line -> FloatArray(line.size) { (if (it % 2 == 0) line[it] * stretch else -line[it] * scaleY).toFloat() } }
            val shapes = root.getValue("objects").jsonObject.values.flatMap { it.jsonObject.getValue("geometries").jsonArray }.mapNotNull { item ->
                val geometry = item.jsonObject
                val properties = geometry["properties"] as? JsonObject ?: return@mapNotNull null
                val code = properties.text("code") ?: return@mapNotNull null
                val polygons = when (geometry.text("type")) {
                    "Polygon" -> listOf(geometry.getValue("arcs").jsonArray)
                    "MultiPolygon" -> geometry.getValue("arcs").jsonArray.map { it.jsonArray }
                    else -> return@mapNotNull null
                }
                val rings = polygons.flatten().map { ring(it.jsonArray, arcs) }.filter { it.size >= 6 }
                if (rings.isEmpty()) null else AreaShape(code, properties.text("name").orEmpty(), properties.text("prefecture").orEmpty(), rings)
            }
            require(shapes.isNotEmpty()) { "경계가 없습니다" }
            return AreaMap(shapes)
        }

        /** 음수 번호 `~i`는 i번 선을 거꾸로 지난다. 이어지는 선의 첫 점은 앞 선의 끝과 같으므로 뺀다. */
        private fun ring(indexes: JsonArray, arcs: List<FloatArray>): FloatArray {
            val points = ArrayList<Float>()
            for (element in indexes) {
                val index = element.jsonPrimitive.int
                val line = arcs[if (index < 0) index.inv() else index]
                val count = line.size / 2
                for (step in (if (points.isEmpty()) 0 else 1) until count) {
                    val at = if (index < 0) count - 1 - step else step
                    points += line[at * 2]
                    points += line[at * 2 + 1]
                }
            }
            return points.toFloatArray()
        }

        private fun JsonArray.cumulative(): IntArray {
            val line = IntArray(size * 2)
            var x = 0
            var y = 0
            forEachIndexed { index, point ->
                x += point.jsonArray[0].jsonPrimitive.int
                y += point.jsonArray[1].jsonPrimitive.int
                line[index * 2] = x
                line[index * 2 + 1] = y
            }
            return line
        }

        private fun JsonObject.pair(key: String) = getValue(key).jsonArray.let { it[0].jsonPrimitive.double to it[1].jsonPrimitive.double }
        private fun JsonObject.text(key: String) = (this[key] as? JsonPrimitive)?.contentOrNull
    }
}

private fun boundsOf(rings: List<FloatArray>): AreaBounds {
    var left = Float.MAX_VALUE
    var top = Float.MAX_VALUE
    var right = -Float.MAX_VALUE
    var bottom = -Float.MAX_VALUE
    for (ring in rings) for (i in ring.indices step 2) {
        left = minOf(left, ring[i])
        right = maxOf(right, ring[i])
        top = minOf(top, ring[i + 1])
        bottom = maxOf(bottom, ring[i + 1])
    }
    return AreaBounds(left, top, right, bottom)
}
