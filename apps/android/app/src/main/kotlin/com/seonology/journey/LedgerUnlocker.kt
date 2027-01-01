package com.seonology.journey

import android.content.ActivityNotFoundException
import android.content.Intent
import android.provider.Settings
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.biometric.AuthenticationRequest
import androidx.biometric.AuthenticationResult
import androidx.biometric.AuthenticationResultCallback
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_STRONG
import androidx.biometric.BiometricManager.Authenticators.DEVICE_CREDENTIAL
import androidx.biometric.BiometricPrompt
import androidx.biometric.registerForAuthenticationResult
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

sealed interface UnlockProblem {
    /** 휴대폰에 화면 잠금이 없어 본인을 확인할 수 없다. */
    data object NoScreenLock : UnlockProblem

    /** 시스템이 알려 준 이유. 이미 휴대폰의 언어로 되어 있다. */
    data class Failed(val message: String) : UnlockProblem
}

/** 지문, 얼굴, 화면 잠금으로 본인을 확인한다. 화면이 시작되기 전(`onCreate`)에 만들어야 결과를 받을 수 있다. */
class LedgerUnlocker(private val activity: ComponentActivity, private val lock: LedgerLockController) {
    /** 취소한 것은 문제가 아니므로 남기지 않는다. */
    var problem by mutableStateOf<UnlockProblem?>(null)
        private set

    private var onUnlocked: (() -> Unit)? = null

    private val launcher = activity.registerForAuthenticationResult(
        object : AuthenticationResultCallback {
            override fun onAuthResult(result: AuthenticationResult) = received(result)
        },
    )

    fun unlock() = ask(null)

    /** 가계부 잠금을 끄는 것처럼 본인만 할 수 있는 일. 이미 풀려 있으면 바로 실행한다. */
    fun confirm(action: () -> Unit) = if (lock.locked) ask(action) else action()

    /** 설정에서 화면 잠금을 만들고 돌아왔을 수 있으므로 앞의 안내를 지운다. */
    fun shown() {
        problem = null
    }

    fun openSecuritySettings() {
        try {
            activity.startActivity(Intent(Settings.ACTION_SECURITY_SETTINGS))
        } catch (_: ActivityNotFoundException) {
            activity.startActivity(Intent(Settings.ACTION_SETTINGS))
        }
    }

    private fun ask(action: (() -> Unit)?) {
        onUnlocked = action
        problem = null
        if (BiometricManager.from(activity).canAuthenticate(BIOMETRIC_STRONG or DEVICE_CREDENTIAL) == BiometricManager.BIOMETRIC_ERROR_NONE_ENROLLED) {
            return failed(UnlockProblem.NoScreenLock)
        }
        // Class3은 BIOMETRIC_STRONG, DeviceCredential은 DEVICE_CREDENTIAL이다.
        launcher.launch(
            AuthenticationRequest.Biometric.Builder(
                activity.getString(R.string.lock_unlock_title), AuthenticationRequest.Biometric.Fallback.DeviceCredential,
            ).setMinStrength(AuthenticationRequest.Biometric.Strength.Class3()).build(),
        )
    }

    private fun received(result: AuthenticationResult) {
        when (result) {
            is AuthenticationResult.Success -> {
                lock.unlock()
                onUnlocked?.invoke()
                onUnlocked = null
            }

            is AuthenticationResult.Error -> when (result.errorCode) {
                BiometricPrompt.ERROR_USER_CANCELED, BiometricPrompt.ERROR_CANCELED, BiometricPrompt.ERROR_NEGATIVE_BUTTON -> onUnlocked = null
                BiometricPrompt.ERROR_NO_DEVICE_CREDENTIAL -> failed(UnlockProblem.NoScreenLock)
                else -> failed(UnlockProblem.Failed(result.errString.toString()))
            }

            else -> Unit // 다른 버튼은 넣지 않았다
        }
    }

    /** 잠긴 화면은 [problem]을 직접 보여 준다. 설정처럼 다른 화면에서 확인을 요청했으면 짧게 알린다. */
    private fun failed(why: UnlockProblem) {
        problem = why
        if (onUnlocked == null) return
        onUnlocked = null
        val message = when (why) {
            UnlockProblem.NoScreenLock -> activity.getString(R.string.lock_no_screen_lock)
            is UnlockProblem.Failed -> why.message
        }
        Toast.makeText(activity, message, Toast.LENGTH_LONG).show()
    }
}
