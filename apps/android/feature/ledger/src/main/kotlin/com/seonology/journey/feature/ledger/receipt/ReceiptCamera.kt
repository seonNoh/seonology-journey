package com.seonology.journey.feature.ledger.receipt

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.Settings
import androidx.activity.compose.LocalActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.compose.CameraXViewfinder
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageCapture
import androidx.camera.core.ImageCaptureException
import androidx.camera.core.Preview
import androidx.camera.core.SurfaceRequest
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.lifecycle.awaitInstance
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.core.net.toUri
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.feature.ledger.R
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.awaitCancellation
import java.io.File
import com.seonology.journey.core.designsystem.R as Design

/** [blocked]이면 권한을 다시 물을 수 없어 설정에서 켜야 한다. */
data class ReceiptCameraState(
    val granted: Boolean,
    val blocked: Boolean = false,
    /** 지금까지 찍은 쪽의 수 */
    val taken: Int = 0,
    /** 「이어서 찍기」. 다음 사진이 마지막 영수증의 다음 쪽이 된다. */
    val continued: Boolean = false,
    val problem: ReceiptCameraProblem? = null,
)

enum class ReceiptCameraProblem { OPEN_FAILED, CAPTURE_FAILED }

/** 문서 스캐너를 쓸 수 없는 휴대폰의 촬영 화면. 찍은 사진은 [onPhoto]가 줄여서 저장한 뒤 원본을 지운다. */
@Composable
internal fun ReceiptCamera(
    taken: Int,
    continued: Boolean,
    onContinued: (Boolean) -> Unit,
    onPhoto: (File) -> Unit,
    onGallery: () -> Unit,
    onDone: () -> Unit,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val activity = LocalActivity.current
    val owner = LocalLifecycleOwner.current
    fun allowed() = ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED

    var granted by remember { mutableStateOf(allowed()) }
    var asked by rememberSaveable { mutableStateOf(false) }
    var blocked by rememberSaveable { mutableStateOf(false) }
    var problem by remember { mutableStateOf<ReceiptCameraProblem?>(null) }
    var surface by remember { mutableStateOf<SurfaceRequest?>(null) }
    // 작은 글자를 읽어야 하므로 속도보다 화질을 우선한다.
    val capture = remember { ImageCapture.Builder().setCaptureMode(ImageCapture.CAPTURE_MODE_MAXIMIZE_QUALITY).build() }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
        granted = ok
        blocked = !ok && activity?.shouldShowRequestPermissionRationale(Manifest.permission.CAMERA) == false
    }

    LaunchedEffect(Unit) {
        if (!granted && !asked) {
            asked = true
            permission.launch(Manifest.permission.CAMERA)
        }
    }
    LifecycleResumeEffect(Unit) {
        granted = allowed() // 설정에서 권한을 바꾸고 돌아온 경우
        onPauseOrDispose { }
    }
    LaunchedEffect(granted, owner) {
        if (!granted) return@LaunchedEffect
        val preview = Preview.Builder().build().apply { setSurfaceProvider { surface = it } }
        var provider: ProcessCameraProvider? = null
        try {
            provider = ProcessCameraProvider.awaitInstance(context)
            provider.unbindAll()
            provider.bindToLifecycle(owner, CameraSelector.DEFAULT_BACK_CAMERA, preview, capture)
            problem = null
            awaitCancellation()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            problem = ReceiptCameraProblem.OPEN_FAILED // 카메라가 없거나 다른 앱이 쓰고 있다
        } finally {
            provider?.unbind(preview, capture)
            surface = null
        }
    }

    ReceiptCameraScreen(
        ReceiptCameraState(granted, blocked, taken, continued, problem),
        onShutter = {
            val file = File.createTempFile("receipt", ".jpg", context.cacheDir)
            capture.takePicture(
                ImageCapture.OutputFileOptions.Builder(file).build(),
                ContextCompat.getMainExecutor(context),
                object : ImageCapture.OnImageSavedCallback {
                    override fun onImageSaved(output: ImageCapture.OutputFileResults) {
                        problem = null
                        onPhoto(file)
                    }

                    override fun onError(exception: ImageCaptureException) {
                        file.delete()
                        problem = ReceiptCameraProblem.CAPTURE_FAILED
                    }
                },
            )
        },
        onContinued = onContinued,
        onGallery = onGallery,
        onAllow = {
            if (blocked) {
                context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, "package:${context.packageName}".toUri()))
            } else {
                permission.launch(Manifest.permission.CAMERA)
            }
        },
        onDone = onDone,
        onClose = onClose,
        modifier = modifier,
    ) { surface?.let { CameraXViewfinder(it, Modifier.fillMaxSize()) } }
}

@Composable
internal fun ReceiptCameraScreen(
    state: ReceiptCameraState,
    onShutter: () -> Unit,
    onContinued: (Boolean) -> Unit,
    onGallery: () -> Unit,
    onAllow: () -> Unit,
    onDone: () -> Unit,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
    viewfinder: @Composable () -> Unit = {},
) {
    val c = JourneyTheme.colors
    Column(modifier.fillMaxSize().background(c.bg).safeDrawingPadding()) {
        Row(Modifier.fillMaxWidth().padding(4.dp), verticalAlignment = Alignment.CenterVertically) {
            JourneyIconButton(JourneyIcons.Close, stringResource(Design.string.action_close), onClose, Modifier.testTag("camera-close"))
            Text(
                stringResource(R.string.receipt_capture_title), Modifier.weight(1f).padding(horizontal = 8.dp).semantics { heading() },
                color = c.text, style = JourneyType.title,
            )
            if (state.taken > 0) JourneyButton(stringResource(R.string.receipt_capture_done), onDone, Modifier.testTag("camera-done"))
        }
        Box(Modifier.weight(1f).fillMaxWidth().background(c.bgWeak), contentAlignment = Alignment.Center) {
            if (state.granted) {
                viewfinder()
            } else {
                EmptyState(
                    stringResource(R.string.receipt_camera_permission), Modifier.verticalScroll(rememberScrollState()),
                    description = stringResource(R.string.receipt_camera_permission_detail), icon = JourneyIcons.Camera,
                    actionLabel = stringResource(if (state.blocked) R.string.receipt_camera_settings else R.string.receipt_camera_allow), onAction = onAllow,
                )
            }
        }
        Column(
            Modifier.fillMaxWidth().padding(JourneySpace.page),
            horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            val message = when (state.problem) {
                ReceiptCameraProblem.OPEN_FAILED -> stringResource(R.string.receipt_camera_open_failed)
                ReceiptCameraProblem.CAPTURE_FAILED -> stringResource(R.string.receipt_camera_capture_failed)
                null -> if (state.taken > 0) stringResource(R.string.receipt_camera_taken, state.taken) else null
            }
            if (message != null) {
                Text(
                    message, Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                    color = if (state.problem == null) c.textSub else c.error, style = JourneyType.sub, textAlign = TextAlign.Center,
                )
            }
            if (state.taken > 0) {
                JourneyChip(stringResource(R.string.receipt_continue), state.continued, { onContinued(!state.continued) }, Modifier.testTag("camera-continue"))
            }
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.weight(1f)) {
                    JourneyIconButton(JourneyIcons.Photos, stringResource(R.string.receipt_gallery), onGallery, Modifier.testTag("camera-gallery"), tint = c.text)
                }
                val enabled = state.granted && state.problem != ReceiptCameraProblem.OPEN_FAILED
                Box(
                    Modifier.testTag("camera-shutter").size(72.dp).clip(JourneyShape.pill).border(4.dp, c.line, JourneyShape.pill).padding(8.dp)
                        .background(if (enabled) c.brand else c.bgSoft, JourneyShape.pill).clickable(enabled = enabled, role = Role.Button, onClick = onShutter),
                    contentAlignment = Alignment.Center,
                ) {
                    JourneyIcon(JourneyIcons.Camera, stringResource(R.string.receipt_shutter), tint = if (enabled) c.brandOn else c.iconSoft)
                }
                Box(Modifier.weight(1f))
            }
        }
    }
}

/** 앱 카메라의 임시 파일인지. 저장한 뒤에 지운다. 갤러리의 원본은 지우지 않는다. */
internal fun Uri.temporaryFile(cacheDir: File): File? =
    path?.takeIf { scheme == "file" }?.let(::File)?.takeIf { it.canonicalFile.parentFile == cacheDir.canonicalFile }
