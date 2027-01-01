package com.seonology.journey.feature.ledger

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory

/** 소스와 문구 파일의 검사. 시험은 모듈 폴더에서 실행된다. */
class LedgerSourceTest {
    private val sources = File("src/main/kotlin").walk().filter { it.extension == "kt" }.toList()

    @Test
    fun `금액에 부동소수점을 쓰지 않는다`() {
        assertTrue(sources.isNotEmpty())
        val banned = Regex("""\b(Double|Float|toDouble|toFloat|roundToInt|roundToLong)\b""")
        // 사진을 돌리고 줄이는 계산이다. 금액을 다루지 않는다.
        val found = sources.filter { it.name != "ReceiptFiles.kt" }.flatMap { file ->
            file.readLines().mapIndexedNotNull { i, line -> if (banned.containsMatchIn(line.substringBefore("//"))) "${file.name}:${i + 1}" else null }
        }
        assertEquals(emptyList<String>(), found)
    }

    @Test
    fun `두 언어의 문구가 같은 키와 같은 자리 표시를 가진다`() {
        fun read(folder: String): Map<String, List<String>> {
            val nodes = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File("src/main/res/$folder/strings_ledger.xml")).getElementsByTagName("string")
            return (0 until nodes.length).associate { i ->
                val node = nodes.item(i)
                node.attributes.getNamedItem("name").nodeValue to Regex("""%\d\$[sd]""").findAll(node.textContent).map { it.value }.sorted().toList()
            }
        }
        val korean = read("values")
        assertEquals(korean, read("values-ja"))
        val used = sources.flatMap { file -> Regex("""R\.string\.(ledger_\w+)""").findAll(file.readText()).map { it.groupValues[1] } }.toSet()
        assertEquals(used, korean.keys)
    }
}
