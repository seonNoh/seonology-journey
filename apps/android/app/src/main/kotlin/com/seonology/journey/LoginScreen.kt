package com.seonology.journey

import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.annotation.StringRes
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.seonology.journey.core.auth.LoginMethod
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import kotlinx.coroutines.launch
import com.seonology.journey.core.designsystem.R as Design

/** [onClose]는 저장된 자료를 보다가 다시 로그인하러 왔을 때만 준다. */
@Composable
fun LoginRoute(viewModel: AppViewModel, onClose: (() -> Unit)? = null) {
    val scope = rememberCoroutineScope()
    val state by viewModel.login.collectAsStateWithLifecycle()
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { viewModel.completeLogin(it.data) }
    BackHandler(enabled = onClose != null) { onClose?.invoke() }
    LoginScreen(state, onClose = onClose, onLogin = { method -> scope.launch { viewModel.loginIntent(method)?.let(launcher::launch) } })
}

@Composable
fun LoginScreen(state: LoginState, onLogin: (LoginMethod) -> Unit, modifier: Modifier = Modifier, onClose: (() -> Unit)? = null) {
    val c = JourneyTheme.colors
    Column(modifier.fillMaxSize().background(c.bg).safeDrawingPadding(), horizontalAlignment = Alignment.CenterHorizontally) {
        if (onClose != null) {
            Box(Modifier.fillMaxWidth().padding(4.dp)) { JourneyIconButton(JourneyIcons.Close, stringResource(Design.string.action_close), onClose) }
        }
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
            Column(
                Modifier.widthIn(max = 480.dp).verticalScroll(rememberScrollState()).padding(JourneySpace.page),
                horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text(stringResource(R.string.app_name), Modifier.semantics { heading() }, color = c.text, style = JourneyType.titleLg)
                state.problem?.let {
                    Text(
                        stringResource(it.text), Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                        color = c.error, style = JourneyType.body, textAlign = TextAlign.Center,
                    )
                }
            }
        }
        Column(Modifier.widthIn(max = 480.dp).fillMaxWidth().padding(JourneySpace.page), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            JourneyButton(
                stringResource(R.string.login_certificate), { onLogin(LoginMethod.CERTIFICATE) },
                Modifier.fillMaxWidth().testTag("login-certificate"), enabled = !state.busy,
            )
            JourneyButton(
                stringResource(R.string.login_password), { onLogin(LoginMethod.PASSWORD) },
                Modifier.fillMaxWidth().testTag("login-password"), JourneyButtonStyle.Secondary, enabled = !state.busy,
            )
        }
    }
}

@get:StringRes
private val LoginProblem.text: Int
    get() = when (this) {
        LoginProblem.NO_BROWSER -> R.string.login_no_browser
        LoginProblem.CONNECT_FAILED -> R.string.login_connect_failed
        LoginProblem.NOT_FINISHED -> R.string.login_not_finished
    }
