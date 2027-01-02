package com.seonology.journey.core.media.convert

import android.content.Context
import android.os.storage.StorageManager
import androidx.core.content.edit
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.File
import java.io.IOException
import javax.inject.Inject
import javax.inject.Singleton

/** 변환할 파일의 종류. 이름은 휴대폰에 저장하는 값이다. */
enum class ConvertKind {
    /** 이 휴대폰의 원본. 번호는 원본의 `upload_items.id`이다. 사진이나 여행의 번호가 바뀌어도 이어진다. */
    LOCAL,

    /** 웹에서 올린 동영상. 번호는 사진의 번호이다. */
    WEB,
}

/** 변환을 시도한 횟수. 끝난 변환은 지운다. */
data class ConvertJob(val kind: ConvertKind, val id: String, val interruptions: Int = 0, val failures: Int = 0) {
    /** 두 번 중단된 파일은 백그라운드의 시간 안에 끝나지 않는 파일로 보고, 앱이 보일 때 이어서 한다. */
    fun canRun(foreground: Boolean) = !gaveUp && (foreground || interruptions < MAX_INTERRUPTIONS)
    val gaveUp: Boolean get() = failures >= MAX_FAILURES

    companion object {
        const val MAX_INTERRUPTIONS = 2
        const val MAX_FAILURES = 3
    }
}

/** 변환 대기열. 앱이 갑자기 꺼져도 중단된 횟수가 남도록 바로 디스크에 쓴다. */
@Singleton
class ConvertStore @Inject constructor(@ApplicationContext context: Context) {
    private val prefs = context.getSharedPreferences("journey_convert", Context.MODE_PRIVATE)

    fun find(kind: ConvertKind, id: String): ConvertJob? = prefs.getString("$kind:$id", null)?.let { job(kind, id, it) }

    /** 번호가 UUIDv7이므로 등록한 순서이다. */
    fun all(kind: ConvertKind): List<ConvertJob> = prefs.all.keys.filter { it.startsWith("$kind:") }.sorted()
        .mapNotNull { find(kind, it.substringAfter(':')) }

    fun save(job: ConvertJob) = prefs.edit(commit = true) { putString("${job.kind}:${job.id}", "${job.interruptions},${job.failures}") }

    fun remove(job: ConvertJob) = prefs.edit(commit = true) { remove("${job.kind}:${job.id}") }

    fun clear() = prefs.edit(commit = true) { clear() }

    private fun job(kind: ConvertKind, id: String, value: String): ConvertJob {
        val (interruptions, failures) = value.split(',').map { it.toIntOrNull() ?: 0 } + listOf(0, 0)
        return ConvertJob(kind, id, interruptions, failures)
    }
}

/** 변환하는 동안 쓰는 폴더. 백업에 넣지 않는다. */
class ConvertFiles(val dir: File, private val freeBytes: (File) -> Long) {
    @Inject
    constructor(@ApplicationContext context: Context) : this(
        File(context.noBackupFilesDir, "convert"),
        { dir ->
            val storage = context.getSystemService(StorageManager::class.java)
            storage.getAllocatableBytes(storage.getUuidForPath(dir))
        },
    )

    fun create(extension: String): File = File.createTempFile(MADE, ".$extension", ready())

    /** 내려받는 파일은 끊긴 곳부터 이어 받도록 이름을 정해 둔다. */
    fun download(mediaId: String) = File(ready(), "$mediaId.part")

    /** 모션 포토에서 꺼낸 동영상. 아직 위치가 남아 있을 수 있다. */
    fun cut(originalId: String) = File(ready(), "cut-$originalId.mp4")

    @Throws(IOException::class)
    fun free(): Long = freeBytes(ready())

    /** 앞선 변환이 갑자기 끝나 남은 파일을 지운다. */
    fun clean() = dir.listFiles { file -> file.name.startsWith(MADE) }.orEmpty().forEach { it.delete() }

    /** 더 받을 필요가 없는 파일을 지운다. */
    fun cleanDownloads(keep: Set<String>) =
        dir.listFiles { file -> file.extension == "part" && file.nameWithoutExtension !in keep }.orEmpty().forEach { it.delete() }

    private fun ready() = dir.apply { mkdirs() }

    private companion object {
        const val MADE = "made-"
    }
}
