package com.seonology.journey.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.seonology.journey.auth.LoginMethod
import com.seonology.journey.ui.components.OutlineButton
import com.seonology.journey.ui.components.PrimaryButton
import com.seonology.journey.ui.theme.JourneyColors
import com.seonology.journey.ui.theme.JourneyDimens

/**
 * 로그인(설계서 8.3, Mobilekit page-login): 흰 지면 단일 컬럼, 가운데 `Journey` 제목,
 * 하단 전체 폭 버튼 묶음(인증서 주 버튼 + 비밀번호 외곽선 버튼), 하단 안전 영역 반영.
 */
@Composable
fun LoginScreen(busy: Boolean, error: String?, onLogin: (LoginMethod) -> Unit) {
    Column(
        Modifier
            .fillMaxSize()
            .background(JourneyColors.White)
            .statusBarsPadding()
            .navigationBarsPadding(),
    ) {
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                Text("Journey", style = MaterialTheme.typography.displaySmall, color = JourneyColors.Text)
                if (error != null) {
                    Spacer(Modifier.height(JourneyDimens.Space8))
                    Text(
                        error,
                        style = MaterialTheme.typography.bodyMedium,
                        color = JourneyColors.Danger,
                        textAlign = TextAlign.Center,
                        modifier = Modifier.padding(horizontal = JourneyDimens.Gutter),
                    )
                }
            }
        }
        Column(
            Modifier
                .fillMaxWidth()
                .heightIn(min = 84.dp)
                .padding(horizontal = JourneyDimens.Gutter, vertical = JourneyDimens.Gutter),
            verticalArrangement = Arrangement.spacedBy(JourneyDimens.Space8),
        ) {
            PrimaryButton("인증서로 로그인", onClick = { onLogin(LoginMethod.CERTIFICATE) }, enabled = !busy)
            OutlineButton("비밀번호로 로그인", onClick = { onLogin(LoginMethod.PASSWORD) }, enabled = !busy)
        }
    }
}
