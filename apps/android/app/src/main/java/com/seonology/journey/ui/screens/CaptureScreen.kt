package com.seonology.journey.ui.screens

import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageCapture
import androidx.camera.core.ImageCaptureException
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.PhotoCamera
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import com.seonology.journey.ui.components.AppHeader
import com.seonology.journey.ui.components.TextAction
import com.seonology.journey.ui.theme.JourneyColors
import com.seonology.journey.ui.theme.JourneyDimens
import java.io.File

/**
 * 앱 안 빠른 촬영(CameraX). 찍은 파일은 바로 업로드 대기열에 들어가고,
 * WorkManager 가 네트워크가 있을 때 올린다(설계서 6.6).
 */
@Composable
fun CaptureScreen(
    newFile: () -> File,
    onCaptured: (File) -> Unit,
    onClose: () -> Unit,
) {
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    var granted by remember {
        mutableStateOf(ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED)
    }
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted = it }
    var message by remember { mutableStateOf<String?>(null) }
    val imageCapture = remember { ImageCapture.Builder().setCaptureMode(ImageCapture.CAPTURE_MODE_MINIMIZE_LATENCY).build() }
    val previewView = remember { PreviewView(context) }

    BackHandler(onBack = onClose)
    LaunchedEffect(Unit) { if (!granted) launcher.launch(Manifest.permission.CAMERA) }

    DisposableEffect(granted) {
        var provider: ProcessCameraProvider? = null
        if (granted) {
            val future = ProcessCameraProvider.getInstance(context)
            future.addListener({
                provider = future.get().also {
                    it.unbindAll()
                    val preview = Preview.Builder().build().also { p -> p.setSurfaceProvider(previewView.surfaceProvider) }
                    runCatching {
                        it.bindToLifecycle(lifecycleOwner, CameraSelector.DEFAULT_BACK_CAMERA, preview, imageCapture)
                    }.onFailure { message = "카메라를 열지 못했습니다" }
                }
            }, ContextCompat.getMainExecutor(context))
        }
        onDispose { provider?.unbindAll() }
    }

    Column(Modifier.fillMaxSize().background(JourneyColors.White).statusBarsPadding()) {
        AppHeader("즉시 촬영", trailing = { TextAction("닫기", onClose) })
        Box(Modifier.weight(1f).fillMaxWidth().background(JourneyColors.Scrim)) {
            if (granted) {
                AndroidView({ previewView }, Modifier.fillMaxSize())
            } else {
                Text(
                    "카메라 권한이 필요합니다",
                    style = MaterialTheme.typography.bodyLarge,
                    color = JourneyColors.OnScrim,
                    modifier = Modifier.align(Alignment.Center),
                )
            }
        }
        Column(
            Modifier.fillMaxWidth().navigationBarsPadding().padding(vertical = JourneyDimens.Gutter),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            message?.let { Text(it, style = MaterialTheme.typography.bodyMedium, color = JourneyColors.TextBody) }
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(
                    Modifier
                        .size(JourneyDimens.ActionButton)
                        .background(JourneyColors.Primary, CircleShape)
                        .clickable(enabled = granted, role = Role.Button) {
                            val file = newFile()
                            imageCapture.takePicture(
                                ImageCapture.OutputFileOptions.Builder(file).build(),
                                ContextCompat.getMainExecutor(context),
                                object : ImageCapture.OnImageSavedCallback {
                                    override fun onImageSaved(output: ImageCapture.OutputFileResults) {
                                        onCaptured(file)
                                        message = "업로드 대기열에 넣었습니다"
                                    }

                                    override fun onError(exception: ImageCaptureException) {
                                        message = "촬영하지 못했습니다"
                                    }
                                },
                            )
                        }
                        .semantics { contentDescription = "셔터" },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(Icons.Outlined.PhotoCamera, contentDescription = null, tint = JourneyColors.OnPrimary, modifier = Modifier.size(26.dp))
                }
            }
        }
    }
}
