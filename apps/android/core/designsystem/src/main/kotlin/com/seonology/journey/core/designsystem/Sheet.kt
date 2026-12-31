package com.seonology.journey.core.designsystem

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Text
import androidx.compose.material3.rememberBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.SecureFlagPolicy
import kotlinx.coroutines.launch

/**
 * 둥글기 32의 시트. 뒤로 가기, 바깥 누르기, 끌어 내리기, 닫기 버튼으로 닫힌다.
 * [dirty]이면 어느 방법으로 닫아도 먼저 묻고, 「저장 안 하고 닫기」를 눌러야 [onDismiss]를 부른다.
 * 저장한 뒤에는 부르는 쪽에서 시트를 화면에서 뺀다. 내용이 길면 [content] 안에서 스크롤한다.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun JourneySheet(
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    title: String? = null,
    dirty: Boolean = false,
    content: @Composable ColumnScope.() -> Unit,
) {
    val c = JourneyTheme.colors
    val scope = rememberCoroutineScope()
    val edited by rememberUpdatedState(dirty)
    var asking by rememberSaveable { mutableStateOf(false) }
    var discarding by remember { mutableStateOf(false) }
    val state = rememberBottomSheetState(
        initialValue = SheetValue.Hidden,
        enabledValues = setOf(SheetValue.Hidden, SheetValue.Expanded),
        confirmValueChange = { target ->
            val ask = target == SheetValue.Hidden && edited && !discarding
            if (ask) asking = true
            !ask
        },
    )

    ModalBottomSheet(
        // 뒤로 가기는 시트가 닫히지 않아도 이 함수를 부르므로 여기서도 확인한다
        onDismissRequest = { if (edited && !discarding) asking = true else onDismiss() },
        modifier = modifier.testTag("sheet"),
        sheetState = state,
        shape = JourneyShape.sheet,
        containerColor = c.bgRaised,
        contentColor = c.text,
        tonalElevation = 0.dp,
        properties = ModalBottomSheetProperties(SecureFlagPolicy.Inherit, !dirty, true),
    ) {
        BackHandler(enabled = dirty) { asking = true }
        if (title != null) {
            Row(
                Modifier.fillMaxWidth().heightIn(min = 56.dp).padding(start = 16.dp, end = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(title, Modifier.weight(1f).semantics { heading() }, style = JourneyType.title)
                JourneyIconButton(
                    JourneyIcons.Close,
                    stringResource(R.string.action_close),
                    onClick = { scope.launch { state.hide() }.invokeOnCompletion { if (!state.isVisible) onDismiss() } },
                    modifier = Modifier.testTag("sheet-close"),
                )
            }
        }
        Column(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, bottom = 16.dp), content = content)
    }

    if (asking) {
        ConfirmDialog(
            title = stringResource(R.string.discard_title),
            confirmLabel = stringResource(R.string.discard_confirm),
            onConfirm = {
                asking = false
                discarding = true
                scope.launch { state.hide() }.invokeOnCompletion { onDismiss() }
            },
            onDismiss = { asking = false },
            message = stringResource(R.string.discard_message),
            dismissLabel = stringResource(R.string.discard_cancel),
            destructive = true,
        )
    }
}
