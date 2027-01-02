package com.seonology.journey.feature.media.album

internal enum class AlbumMove { FIRST, FORWARD, BACKWARD, LAST }

/** 고른 사진을 옮긴 순서. 고른 사진끼리의 순서는 유지한다. */
internal object AlbumOrder {
    /**
     * [full]은 아직 받지 못한 사진까지 든 전체 순서, [visible]은 화면에 보이는 사진이다.
     * 보이는 사진끼리만 자리를 바꾸고 보이지 않는 사진은 제자리에 둔다.
     */
    fun move(full: List<String>, visible: Set<String>, selected: Set<String>, move: AlbumMove): List<String> {
        val moved = moved(full.filter { it in visible }, selected, move).iterator()
        return full.map { if (it in visible) moved.next() else it }
    }

    private fun moved(ids: List<String>, selected: Set<String>, move: AlbumMove): List<String> = when (move) {
        AlbumMove.FIRST -> ids.partition { it in selected }.let { (picked, rest) -> picked + rest }
        AlbumMove.LAST -> ids.partition { it in selected }.let { (picked, rest) -> rest + picked }
        AlbumMove.FORWARD -> step(ids, selected)
        AlbumMove.BACKWARD -> step(ids.asReversed(), selected).asReversed()
    }

    /** 한 칸씩 앞으로. 맨 앞에 닿은 사진은 그대로 둔다. */
    private fun step(ids: List<String>, selected: Set<String>): List<String> {
        val result = ids.toMutableList()
        for (i in 1 until result.size) {
            if (result[i] in selected && result[i - 1] !in selected) result[i] = result[i - 1].also { result[i - 1] = result[i] }
        }
        return result
    }
}
