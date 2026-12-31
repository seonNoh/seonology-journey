package com.seonology.journey.core.auth

import android.annotation.SuppressLint
import android.content.Context
import android.util.Base64
import android.util.Log
import com.google.crypto.tink.Aead
import com.google.crypto.tink.KeyTemplates
import com.google.crypto.tink.RegistryConfiguration
import com.google.crypto.tink.aead.AeadConfig
import com.google.crypto.tink.integration.android.AndroidKeysetManager
import dagger.hilt.android.qualifiers.ApplicationContext
import net.openid.appauth.AuthState
import javax.inject.Inject

/**
 * 로그인 상태를 Android Keystore 기반 Tink AEAD로 암호화해 보관한다.
 * 아래 이름 다섯 개는 1.15.1과 같다. 하나라도 바꾸면 덮어 설치한 뒤 로그인이 풀린다.
 */
class AuthStateStore @Inject constructor(@ApplicationContext context: Context) {
    private val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    private val aead: Aead by lazy {
        AeadConfig.register()
        AndroidKeysetManager.Builder()
            .withSharedPref(context, KEYSET_NAME, KEYSET_PREFS)
            .withKeyTemplate(KeyTemplates.get("AES256_GCM"))
            .withMasterKeyUri(MASTER_KEY_URI)
            .build()
            .keysetHandle
            .getPrimitive(RegistryConfiguration.get(), Aead::class.java)
    }

    /** 저장된 상태가 있는지. 복호화하지 못해도 true이다. */
    val exists: Boolean get() = prefs.contains(KEY_STATE)

    fun read(): AuthState? {
        val stored = prefs.getString(KEY_STATE, null) ?: return null
        return runCatching {
            val plain = aead.decrypt(Base64.decode(stored, Base64.NO_WRAP), ASSOCIATED_DATA)
            AuthState.jsonDeserialize(String(plain, Charsets.UTF_8))
        }.onFailure { Log.w(TAG, "저장된 로그인 상태를 읽지 못함: ${it.javaClass.simpleName}") }.getOrNull()
    }

    /**
     * 새 갱신 토큰을 포함한 상태 전체를 한 값으로 암호화해 바로 기록한다.
     * 서버가 갱신할 때마다 이전 갱신 토큰을 폐기하므로 `apply`로 미루지 않는다.
     */
    @SuppressLint("ApplySharedPref", "UseKtx")
    fun write(state: AuthState): Boolean = runCatching {
        val cipher = aead.encrypt(state.jsonSerializeString().toByteArray(Charsets.UTF_8), ASSOCIATED_DATA)
        prefs.edit().putString(KEY_STATE, Base64.encodeToString(cipher, Base64.NO_WRAP)).commit()
    }.getOrElse {
        Log.w(TAG, "로그인 상태를 저장하지 못함: ${it.javaClass.simpleName}")
        false
    }

    @SuppressLint("ApplySharedPref", "UseKtx")
    fun clear() {
        prefs.edit().remove(KEY_STATE).commit()
    }

    private companion object {
        const val TAG = "JourneyAuth"
        const val PREFS = "journey_auth"
        const val KEY_STATE = "auth_state"
        const val KEYSET_PREFS = "journey_auth_keyset"
        const val KEYSET_NAME = "auth_state_keyset"
        const val MASTER_KEY_URI = "android-keystore://journey_auth_master_key"
        val ASSOCIATED_DATA = "journey-android-auth-state".toByteArray(Charsets.UTF_8)
    }
}
