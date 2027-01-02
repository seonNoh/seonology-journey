package com.seonology.journey.core.media.motion

import java.nio.ByteBuffer

/** 시험용 모션 포토 */
internal object MotionSample {
    fun item(semantic: String, length: Long?) =
        """<rdf:li rdf:parseType="Resource"><Container:Item Item:Mime="x/y" Item:Semantic="$semantic"${length?.let { " Item:Length=\"$it\"" }.orEmpty()}/></rdf:li>"""

    fun xmp(vararg items: String, flag: String = """Camera:MotionPhoto="1"""") =
        """<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description
        xmlns:Camera="http://ns.google.com/photos/1.0/camera/" xmlns:Container="http://ns.google.com/photos/1.0/container/"
        xmlns:Item="http://ns.google.com/photos/1.0/container/item/" $flag><Container:Directory><rdf:Seq>${items.joinToString("")}</rdf:Seq>
        </Container:Directory></rdf:Description></rdf:RDF></x:xmpmeta>"""

    /** XMP가 든 가장 작은 JPEG */
    fun jpeg(xmp: String): ByteArray {
        val body = "http://ns.adobe.com/xap/1.0/\u0000$xmp".toByteArray()
        val frame = byteArrayOf(-1, -64, 0, 11, 8, 0, 1, 0, 1, 1, 1, 17, 0)
        return byteArrayOf(-1, -40, -1, -31) + ByteBuffer.allocate(2).putShort((body.size + 2).toShort()).array() + body + frame + byteArrayOf(-1, -39)
    }

    /** 사진 뒤에 `ftyp`로 시작하고 [tail]로 끝나는 파일이 붙어 있다. */
    fun photo(tail: String): ByteArray {
        val video = ByteBuffer.allocate(8).putInt(8).put("ftyp".toByteArray()).array() + tail.toByteArray()
        return jpeg(xmp(item("Primary", null), item("MotionPhoto", video.size.toLong()))) + video
    }
}
