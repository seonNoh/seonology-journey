package com.seonology.journey.feature.places.list

import org.junit.Assert.assertEquals
import org.junit.Test
import org.w3c.dom.Element
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory

/** 두 언어의 키와 배열의 길이가 같고, 일본어 문구에 한글이 없는지 확인한다. */
class PlaceStringsTest {
    private fun read(folder: String): Map<String, List<String>> {
        val root = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File("src/main/res/$folder/strings_places.xml")).documentElement
        return (0 until root.childNodes.length).mapNotNull { root.childNodes.item(it) as? Element }.associate { entry ->
            val items = entry.getElementsByTagName("item")
            entry.getAttribute("name") to if (items.length == 0) listOf(entry.textContent) else (0 until items.length).map { items.item(it).textContent }
        }
    }

    @Test
    fun `한국어와 일본어의 문구가 짝을 이룬다`() {
        val korean = read("values")
        val japanese = read("values-ja")
        assertEquals(korean.mapValues { it.value.size }, japanese.mapValues { it.value.size })
        assertEquals(korean.mapValues { arguments(it.value) }, japanese.mapValues { arguments(it.value) })
        assertEquals(emptyList<String>(), japanese.filterValues { texts -> texts.any { text -> text.any { it in '가'..'힣' } } }.keys.toList())
    }

    private fun arguments(texts: List<String>) = texts.flatMap { text -> Regex("""%\d\$,?[sd]""").findAll(text).map { it.value } }.sorted()
}
