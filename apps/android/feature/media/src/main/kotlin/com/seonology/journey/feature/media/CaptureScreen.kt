package com.seonology.journey.feature.media

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.location.Location
import android.location.LocationManager
import android.os.CancellationSignal
import android.os.SystemClock
import android.provider.Settings
import androidx.activity.compose.BackHandler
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
import androidx.compose.runtime.mutableIntStateOf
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
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.media.UploadQueue
import com.seonology.journey.core.model.ActiveTrip
import com.seonology.journey.core.sync.SyncEngine
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import java.io.File
import java.time.LocalDate
import java.util.concurrent.TimeUnit
import com.seonology.journey.core.designsystem.R as Design

/** 찍은 사진을 넣을 여행. 여행이 없으면 [id]가 null이다. */
data class CaptureTarget(val id: String?, val title: String? = null)

@HiltViewModel(assistedFactory = CaptureViewModel.Factory::class)
class CaptureViewModel @AssistedInject constructor(
    @Assisted tripId: String?,
    trips: TripDao,
    engine: SyncEngine,
    private val uploads: UploadQueue,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(tripId: String?): CaptureViewModel
    }

    /** 여행을 읽기 전에는 null이다. */
    val target = combine(trips.observeAll(), engine.idAliases) { all, aliases ->
        val trip = tripId?.let { id -> all.find { it.id == (aliases[id] ?: id) } } ?: ActiveTrip.select(all, LocalDate.now())
        CaptureTarget(trip?.id, trip?.title)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    fun newFile(): File = uploads.newCaptureFile()
    fun captured(tripId: String, file: File) = uploads.addCaptured(tripId, file)
}

enum class CameraProblem { OPEN_FAILED, CAPTURE_FAILED }

/** [blocked]이면 권한을 다시 물을 수 없어 설정에서 켜야 한다. */
data class CaptureState(
    val granted: Boolean,
    val blocked: Boolean = false,
    val target: CaptureTarget? = null,
    val taken: Int = 0,
    val problem: CameraProblem? = null,
)

/** 사진에 적을 위치. 위치를 이미 허용한 경우에만 읽으며, 촬영 화면에서는 권한을 묻지 않는다. 10분이 지난 위치는 쓰지 않는다. */
@SuppressLint("MissingPermission") // 먼저 확인하고, 그사이 거둔 권한은 runCatching이 처리한다
private fun lastLocation(context: Context): Location? {
    val allowed = listOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION)
        .any { ContextCompat.checkSelfPermission(context, it) == PackageManager.PERMISSION_GRANTED }
    if (!allowed) return null
    val manager = context.getSystemService(LocationManager::class.java)
    return manager.getProviders(true).mapNotNull { runCatching { manager.getLastKnownLocation(it) }.getOrNull() }
        .filter { SystemClock.elapsedRealtimeNanos() - it.elapsedRealtimeNanos < TimeUnit.MINUTES.toNanos(10) }
        .maxByOrNull { it.elapsedRealtimeNanos }
}

/** 촬영 화면이 열려 있는 동안 위치를 새로 받아, 셔터를 누를 때 [lastLocation]으로 읽게 한다. */
@SuppressLint("MissingPermission")
private fun refreshLocation(context: Context, cancel: CancellationSignal) {
    val manager = context.getSystemService(LocationManager::class.java)
    val providers = manager.getProviders(true)
    val provider = listOf(LocationManager.FUSED_PROVIDER, LocationManager.GPS_PROVIDER, LocationManager.NETWORK_PROVIDER)
        .firstOrNull { it in providers } ?: return
    try {
        manager.getCurrentLocation(provider, cancel, ContextCompat.getMainExecutor(context)) { }
    } catch (_: SecurityException) {
        // 위치를 허용하지 않았으면 위치 없이 찍는다
    }
}

/** 연속으로 찍을 수 있고, 찍는 즉시 갤러리와 대기열에 들어간다. */
@Composable
fun CaptureRoute(
    tripId: String?,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: CaptureViewModel = hiltViewModel<CaptureViewModel, CaptureViewModel.Factory>(creationCallback = { it.create(tripId) }),
) {
    val context = LocalContext.current
    val activity = LocalActivity.current
    val owner = LocalLifecycleOwner.current
    fun allowed() = ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED

    val target by viewModel.target.collectAsStateWithLifecycle()
    var granted by remember { mutableStateOf(allowed()) }
    var asked by rememberSaveable { mutableStateOf(false) }
    var blocked by rememberSaveable { mutableStateOf(false) }
    var taken by rememberSaveable { mutableIntStateOf(0) }
    var problem by remember { mutableStateOf<CameraProblem?>(null) }
    var surface by remember { mutableStateOf<SurfaceRequest?>(null) }
    val capture = remember { ImageCapture.Builder().setCaptureMode(ImageCapture.CAPTURE_MODE_MINIMIZE_LATENCY).build() }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
        granted = ok
        blocked = !ok && activity?.shouldShowRequestPermissionRationale(Manifest.permission.CAMERA) == false
    }

    BackHandler(onBack = onClose)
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
    LifecycleResumeEffect(Unit) {
        val cancel = CancellationSignal()
        refreshLocation(context, cancel)
        onPauseOrDispose { cancel.cancel() }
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
            problem = CameraProblem.OPEN_FAILED // 카메라가 없거나 다른 앱이 쓰고 있다
        } finally {
            provider?.unbind(preview, capture)
            surface = null
        }
    }

    CaptureScreen(
        state = CaptureState(granted, blocked, target, taken, problem),
        onShutter = { trip ->
            val file = viewModel.newFile()
            capture.takePicture(
                ImageCapture.OutputFileOptions.Builder(file)
                    .setMetadata(ImageCapture.Metadata().apply { location = lastLocation(context) }).build(),
                ContextCompat.getMainExecutor(context),
                object : ImageCapture.OnImageSavedCallback {
                    override fun onImageSaved(output: ImageCapture.OutputFileResults) {
                        viewModel.captured(trip, file)
                        taken++
                        problem = null
                    }

                    override fun onError(exception: ImageCaptureException) {
                        file.delete()
                        problem = CameraProblem.CAPTURE_FAILED
                    }
                },
            )
        },
        onAllow = {
            if (blocked) {
                context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, "package:${context.packageName}".toUri()))
            } else {
                permission.launch(Manifest.permission.CAMERA)
            }
        },
        onClose = onClose,
        modifier = modifier,
    ) { surface?.let { CameraXViewfinder(it, Modifier.fillMaxSize()) } }
}

@Composable
fun CaptureScreen(
    state: CaptureState,
    onShutter: (tripId: String) -> Unit,
    onAllow: () -> Unit,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
    viewfinder: @Composable () -> Unit = {},
) {
    val c = JourneyTheme.colors
    val trip = state.target?.id
    Column(modifier.fillMaxSize().background(c.bg).safeDrawingPadding()) {
        Row(Modifier.fillMaxWidth().padding(4.dp), verticalAlignment = Alignment.CenterVertically) {
            JourneyIconButton(JourneyIcons.Close, stringResource(Design.string.action_close), onClose, Modifier.testTag("camera-close"))
            Column(Modifier.weight(1f).padding(horizontal = 8.dp)) {
                Text(stringResource(R.string.camera_title), Modifier.semantics { heading() }, color = c.text, style = JourneyType.title)
                state.target?.title?.let { Text(it, color = c.textSub, style = JourneyType.sub) }
            }
        }
        Box(Modifier.weight(1f).fillMaxWidth().background(c.bgWeak), contentAlignment = Alignment.Center) {
            when {
                state.target != null && trip == null -> EmptyState(stringResource(R.string.camera_no_trip), icon = JourneyIcons.Trips)
                !state.granted -> EmptyState(
                    stringResource(R.string.camera_permission),
                    Modifier.verticalScroll(rememberScrollState()),
                    description = stringResource(R.string.camera_permission_detail),
                    icon = JourneyIcons.Camera,
                    actionLabel = stringResource(if (state.blocked) R.string.camera_permission_settings else R.string.camera_permission_allow),
                    onAction = onAllow,
                )

                else -> viewfinder()
            }
        }
        Column(
            Modifier.fillMaxWidth().padding(JourneySpace.page),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            val message = when (state.problem) {
                CameraProblem.OPEN_FAILED -> stringResource(R.string.camera_open_failed)
                CameraProblem.CAPTURE_FAILED -> stringResource(R.string.camera_capture_failed)
                null -> if (state.taken > 0) stringResource(R.string.camera_captured, state.taken) else null
            }
            if (message != null) {
                Text(
                    message, Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                    color = if (state.problem == null) c.textSub else c.error, style = JourneyType.sub, textAlign = TextAlign.Center,
                )
            }
            val enabled = state.granted && trip != null && state.problem != CameraProblem.OPEN_FAILED
            Box(
                Modifier.testTag("camera-shutter").size(72.dp).clip(JourneyShape.pill).border(4.dp, c.line, JourneyShape.pill).padding(8.dp)
                    .background(if (enabled) c.brand else c.bgSoft, JourneyShape.pill)
                    .clickable(enabled = enabled, role = Role.Button) { trip?.let(onShutter) },
                contentAlignment = Alignment.Center,
            ) {
                JourneyIcon(JourneyIcons.Camera, stringResource(R.string.camera_shutter), tint = if (enabled) c.brandOn else c.iconSoft)
            }
        }
    }
}
