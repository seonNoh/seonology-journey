package com.seonology.journey.feature.places.visited

/**
 * 지역 이름의 언어별 표기. 경계 파일과 서버의 이름은 그 나라의 글자뿐이다.
 * 일본어 화면에 한글이 나오지 않도록 한국의 시·군·구는 국어의 로마자 표기법으로 적는다.
 */
object AreaNames {
    fun shown(name: String, japanese: Boolean): String = if (japanese && name.any { it in HANGUL }) romanize(name) else name

    /** 지역 번호로 정하는 표시 순서이며 `places_kr_regions` 배열의 순서와 같다. */
    val KR_REGIONS = listOf(
        "서울특별시", "부산광역시", "대구광역시", "인천광역시", "대전광역시", "울산광역시", "세종특별자치시", "경기도",
        "강원특별자치도", "충청북도", "충청남도", "전북특별자치도", "전남광주통합특별시", "경상북도", "경상남도", "제주특별자치도",
    )

    /** `고양시덕양구`는 `Goyang-si Deogyang-gu`로 적는다. 행정구역 단위의 앞에는 붙임표를 넣고 그 사이의 소리 변화는 적지 않는다. */
    fun romanize(name: String): String {
        val city = name.indexOf('시')
        val parts = if (city in 1 until name.length - 2) listOf(name.substring(0, city + 1), name.substring(city + 1)) else listOf(name)
        return parts.joinToString(" ") { part ->
            val unit = UNITS[part.last()]
            // `중구`와 `동구`도 단위를 뺀 한 글자가 이름이다
            if (unit != null && part.length > 1) "${word(part.dropLast(1))}-$unit" else word(part)
        }
    }

    private fun word(text: String): String {
        val syllables = text.map { Syllable.of(it) }
        val out = StringBuilder()
        syllables.forEachIndexed { index, now ->
            if (now == null) {
                out.append(text[index])
                return@forEachIndexed
            }
            val before = syllables.getOrNull(index - 1)
            val after = syllables.getOrNull(index + 1)
            out.append(initial(before, now)).append(VOWELS[now.vowel]).append(final(now, after))
        }
        return out.toString().replaceFirstChar { it.uppercaseChar() }
    }

    private fun initial(before: Syllable?, now: Syllable): String {
        val last = before?.last ?: NONE
        return when {
            now.first == RIEUL && last == L -> "l"
            now.first == RIEUL && last == N -> "l"
            now.first == RIEUL && last != NONE -> "n"
            now.first == NIEUN && last == L -> "l"
            else -> INITIALS[now.first]
        }
    }

    private fun final(now: Syllable, after: Syllable?): String {
        if (now.last == NONE) return ""
        if (after == null) return FINALS[now.last]
        if (after.first == SILENT) return LINKED[now.last]
        val nasal = after.first == NIEUN || after.first == MIEUM
        return when {
            now.last == N && after.first == RIEUL -> "l"
            nasal || after.first == RIEUL && now.last != L -> NASALS[FINALS[now.last]] ?: FINALS[now.last]
            else -> FINALS[now.last]
        }
    }

    private class Syllable(val first: Int, val vowel: Int, val last: Int) {
        companion object {
            fun of(char: Char): Syllable? = if (char !in HANGUL) null else (char - HANGUL.first).let { Syllable(it / 588, it % 588 / 28, it % 28) }
        }
    }

    private val HANGUL = '가'..'힣'
    private val UNITS = mapOf('시' to "si", '군' to "gun", '구' to "gu")
    private val INITIALS = listOf("g", "kk", "n", "d", "tt", "r", "m", "b", "pp", "s", "ss", "", "j", "jj", "ch", "k", "t", "p", "h")
    private val VOWELS = listOf("a", "ae", "ya", "yae", "eo", "e", "yeo", "ye", "o", "wa", "wae", "oe", "yo", "u", "wo", "we", "wi", "yu", "eu", "ui", "i")

    /** 받침. 뒤에 모음이 없을 때의 소리이다. */
    private val FINALS = listOf(
        "", "k", "k", "k", "n", "n", "n", "t", "l", "k", "m", "l", "l", "l", "p", "l", "m", "p", "p", "t", "t", "ng", "t", "t", "k", "t", "p", "t",
    )

    /** 뒤에 모음이 올 때의 소리. 지역 이름에 쓰는 홑받침만 다르게 적는다. */
    private val LINKED = listOf(
        "", "g", "kk", "ks", "n", "nj", "n", "d", "r", "lg", "lm", "lb", "ls", "lt", "lp", "r", "m", "b", "ps", "s", "ss", "ng", "j", "ch", "k", "t", "p", "",
    )
    private val NASALS = mapOf("k" to "ng", "t" to "n", "p" to "m")
    private const val NONE = 0
    private const val N = 4
    private const val L = 8
    private const val NIEUN = 2
    private const val RIEUL = 5
    private const val MIEUM = 6
    private const val SILENT = 11
}
