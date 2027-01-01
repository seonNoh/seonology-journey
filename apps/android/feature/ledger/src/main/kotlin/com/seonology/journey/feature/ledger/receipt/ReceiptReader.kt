package com.seonology.journey.feature.ledger.receipt

import android.content.Context
import android.graphics.Rect
import android.net.Uri
import androidx.hilt.work.HiltWorker
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.google.android.gms.common.moduleinstall.ModuleInstall
import com.google.android.gms.common.moduleinstall.ModuleInstallRequest
import com.google.android.gms.tasks.Task
import com.google.mlkit.vision.common.InputImage
import com.google.mlkit.vision.documentscanner.GmsDocumentScanner
import com.google.mlkit.vision.documentscanner.GmsDocumentScannerOptions
import com.google.mlkit.vision.documentscanner.GmsDocumentScanning
import com.google.mlkit.vision.text.Text
import com.google.mlkit.vision.text.TextRecognition
import com.google.mlkit.vision.text.TextRecognizer
import com.google.mlkit.vision.text.japanese.JapaneseTextRecognizerOptions
import com.google.mlkit.vision.text.korean.KoreanTextRecognizerOptions
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import java.io.File
import java.util.concurrent.Executor
import javax.inject.Inject
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/** 저장한 사진의 글자를 휴대폰에서 읽는다. 시험에서는 정한 글을 돌려주는 것으로 바꾼다. */
fun interface ReceiptReader {
    suspend fun read(files: List<File>): RecognizedText
}

/** 일본어와 한국어 인식기를 모두 쓴다. 모듈을 아직 받지 못했거나 읽지 못하면 빈 글이며, 촬영과 저장은 계속된다. */
class MlKitReceiptReader @Inject constructor(@param:ApplicationContext private val context: Context) : ReceiptReader {
    override suspend fun read(files: List<File>): RecognizedText = withContext(Dispatchers.Default) {
        withTimeoutOrNull(TIMEOUT_MS) {
            RecognizedText(japanese = recognize(japanese(), files), korean = recognize(korean(), files))
        } ?: RecognizedText()
    }

    private suspend fun recognize(recognizer: TextRecognizer, files: List<File>): String = recognizer.use {
        try {
            files.map { file -> rows(it.process(InputImage.fromFilePath(context, Uri.fromFile(file))).await()) }.joinToString("\n")
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            ""
        }
    }

    private fun rows(text: Text): String = ReceiptRows.join(
        text.textBlocks.flatMap { it.lines }.mapNotNull { line -> line.boundingBox?.let { box: Rect -> TextPiece(line.text, box.left, box.top, box.bottom) } },
    )

    companion object {
        private const val TIMEOUT_MS = 10_000L

        internal fun japanese(): TextRecognizer = TextRecognition.getClient(JapaneseTextRecognizerOptions.Builder().build())
        internal fun korean(): TextRecognizer = TextRecognition.getClient(KoreanTextRecognizerOptions.Builder().build())
    }
}

/** 인식된 글 한 조각과 사진에서의 위치 */
internal data class TextPiece(val text: String, val left: Int, val top: Int, val bottom: Int)

/** 인식기는 왼쪽의 「合計」와 오른쪽의 금액을 다른 묶음으로 돌려준다. 같은 높이의 조각을 한 줄로 잇는다. */
internal object ReceiptRows {
    fun join(pieces: List<TextPiece>): String {
        val rows = mutableListOf<MutableList<TextPiece>>()
        for (piece in pieces.sortedBy { it.top + it.bottom }) {
            val center = (piece.top + piece.bottom) / 2
            val row = rows.lastOrNull()?.takeIf { center in it.last().top..it.last().bottom }
            if (row == null) rows += mutableListOf(piece) else row += piece
        }
        return rows.joinToString("\n") { row -> row.sortedBy { it.left }.joinToString(" ") { it.text } }
    }
}

/** 구글 라이브러리의 작업이 끝나기를 기다린다. */
internal suspend fun <T> Task<T>.await(): T = suspendCancellableCoroutine { continuation ->
    addOnCompleteListener(Executor { it.run() }) { task ->
        val error = task.exception
        when {
            error != null -> continuation.resumeWithException(error)
            task.isCanceled -> continuation.cancel()
            else -> continuation.resume(task.result)
        }
    }
}

/** 문서 스캐너. 모서리를 찾아 자동으로 찍고 잘라낸다. 카메라 권한이 필요 없다. */
internal object ReceiptScanner {
    const val PAGE_LIMIT = 10

    fun client(): GmsDocumentScanner = GmsDocumentScanning.getClient(
        GmsDocumentScannerOptions.Builder()
            .setScannerMode(GmsDocumentScannerOptions.SCANNER_MODE_FULL)
            .setPageLimit(PAGE_LIMIT)
            .setGalleryImportAllowed(true)
            .setResultFormats(GmsDocumentScannerOptions.RESULT_FORMAT_JPEG)
            .build(),
    )
}

/**
 * 문서 스캐너와 글자 인식 모듈을 와이파이에서 미리 받는다. 이미 받았으면 바로 끝난다.
 * `:app`이 로그인한 뒤에 [schedule]을 부른다. 받지 못해도 처음 쓸 때 Play 서비스가 다시 받는다.
 */
@HiltWorker
class ReceiptModulesWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        val japanese = MlKitReceiptReader.japanese()
        val korean = MlKitReceiptReader.korean()
        return try {
            val request = ModuleInstallRequest.Builder().addApi(ReceiptScanner.client()).addApi(japanese).addApi(korean).build()
            ModuleInstall.getClient(applicationContext).installModules(request).await()
            Result.success()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            Result.failure() // Play 서비스가 없거나 지원하지 않는 휴대폰
        } finally {
            japanese.close()
            korean.close()
        }
    }

    companion object {
        const val WORK = "receipt-modules"

        fun schedule(context: Context) {
            val wifi = Constraints.Builder().setRequiredNetworkType(NetworkType.UNMETERED).build()
            WorkManager.getInstance(context).enqueueUniqueWork(
                WORK, ExistingWorkPolicy.KEEP, OneTimeWorkRequestBuilder<ReceiptModulesWorker>().setConstraints(wifi).build(),
            )
        }
    }
}
