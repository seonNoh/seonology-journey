package com.seonology.journey.core.media.face

import android.content.Context
import android.graphics.Bitmap
import android.graphics.ImageDecoder
import android.net.Uri
import android.util.Log
import com.google.android.gms.common.moduleinstall.ModuleInstall
import com.google.android.gms.tasks.Task
import com.google.mlkit.vision.common.InputImage
import com.google.mlkit.vision.face.FaceDetection
import com.google.mlkit.vision.face.FaceDetectorOptions
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import javax.inject.Inject
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.roundToInt

/** 사진에서 찾은 얼굴 하나. 각도의 단위는 도이며 0이 정면이다. */
data class FaceTraits(val leftEyeOpen: Float?, val rightEyeOpen: Float?, val yaw: Float, val pitch: Float, val area: Float)

/** 연속 사진의 대표를 고를 때 쓰는 점수. 눈을 뜨고 정면을 볼수록 1에 가깝다. */
object FaceScore {
    private const val SIDE = 45f // 이보다 돌리면 정면 점수가 0이다

    /** 얼굴이 없으면 null이다. 크게 찍힌 얼굴의 비중이 크다. */
    fun of(faces: List<FaceTraits>): Double? {
        val total = faces.sumOf { it.area.toDouble() }
        if (total <= 0) return null
        return (faces.sumOf { it.score() * it.area } / total).coerceIn(0.0, 1.0)
    }

    /** 한쪽 눈만 감아도 낮은 점수를 준다. 옆얼굴처럼 눈을 판정하지 못하면 보이는 눈만 쓰고, 둘 다 없으면 0.5로 본다. */
    private fun FaceTraits.score(): Double {
        val eyes = listOfNotNull(leftEyeOpen, rightEyeOpen).minOrNull() ?: 0.5f
        return eyes.toDouble() * (1 - abs(yaw) / SIDE).coerceAtLeast(0f) * (1 - abs(pitch) / SIDE).coerceAtLeast(0f)
    }
}

interface FaceFinder {
    /** 얼굴을 찾는 모델이 휴대폰에 있는지 확인한다. 없으면 내려받기를 예약하고 false를 돌려준다. */
    suspend fun isReady(): Boolean
    suspend fun find(photo: Uri): List<FaceTraits>
}

/** 원본을 등록할 때 `face_score`에 넣을 값을 계산한다. */
class FaceScorer @Inject constructor(private val finder: FaceFinder) {
    /** 얼굴이 없거나, 모델이 아직 없거나, 사진을 읽지 못하면 null이다. 점수가 없어도 사진은 올린다. */
    suspend fun score(photo: Uri): Double? = try {
        if (finder.isReady()) FaceScore.of(finder.find(photo)) else null
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) { // Play 서비스가 없거나 지원하지 않는 휴대폰
        Log.w("FaceScorer", "얼굴 점수를 계산하지 못함: ${e.javaClass.simpleName}")
        null
    }
}

/** 모델은 앱에 넣지 않고 Play 서비스가 내려받는다. 사진은 휴대폰 안에서만 처리한다. */
class MlKitFaceFinder @Inject constructor(@param:ApplicationContext private val context: Context) : FaceFinder {
    private val options = FaceDetectorOptions.Builder().setPerformanceMode(FaceDetectorOptions.PERFORMANCE_MODE_FAST)
        .setClassificationMode(FaceDetectorOptions.CLASSIFICATION_MODE_ALL).build()

    override suspend fun isReady(): Boolean = FaceDetection.getClient(options).use { detector ->
        val modules = ModuleInstall.getClient(context)
        modules.areModulesAvailable(detector).await().areModulesAvailable().also { ready ->
            if (!ready) modules.deferredInstall(detector).await()
        }
    }

    override suspend fun find(photo: Uri): List<FaceTraits> {
        val image = withContext(Dispatchers.IO) { decode(photo) }
        try {
            return FaceDetection.getClient(options).use { detector ->
                detector.process(InputImage.fromBitmap(image, 0)).await().map {
                    FaceTraits(
                        it.leftEyeOpenProbability, it.rightEyeOpenProbability, it.headEulerAngleY, it.headEulerAngleX,
                        area = it.boundingBox.width().toFloat() * it.boundingBox.height(),
                    )
                }
            }
        } finally {
            image.recycle()
        }
    }

    /** 사진의 방향을 적용해 작게 읽는다. */
    private fun decode(photo: Uri): Bitmap = ImageDecoder.decodeBitmap(ImageDecoder.createSource(context.contentResolver, photo)) { decoder, info, _ ->
        val scale = MAX_SIDE / max(info.size.width, info.size.height).toDouble()
        if (scale < 1) decoder.setTargetSize((info.size.width * scale).roundToInt().coerceAtLeast(1), (info.size.height * scale).roundToInt().coerceAtLeast(1))
        decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
    }

    private companion object {
        const val MAX_SIDE = 1_280.0
    }
}

private suspend fun <T> Task<T>.await(): T = suspendCancellableCoroutine { continuation ->
    addOnCompleteListener { task ->
        val error = task.exception
        when {
            task.isCanceled -> continuation.cancel()
            error != null -> continuation.resumeWithException(error)
            else -> continuation.resume(task.result)
        }
    }
}
