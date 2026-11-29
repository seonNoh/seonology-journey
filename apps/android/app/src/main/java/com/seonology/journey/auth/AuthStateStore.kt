package com.seonology.journey.auth

import android.annotation.SuppressLint
import android.content.Context
import android.util.Base64
import com.google.crypto.tink.Aead
import com.google.crypto.tink.KeyTemplates
import com.google.crypto.tink.RegistryConfiguration
import com.google.crypto.tink.aead.AeadConfig
import com.google.crypto.tink.integration.android.AndroidKeysetManager
import net.openid.appauth.AuthState

/**
 * AppAuth AuthState 직렬화 본문을 Android Keystore 기반 Tink AEAD 로 암호화해 보관한다(설계서 4.3).
 * Tink 키셋은 Keystore 의 AES-GCM 마스터 키로 감싸서 별도 SharedPreferences 에 둔다.
 */
class AuthStateStore(context: Context) {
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

    fun read(): AuthState? {
        val stored = prefs.getString(KEY_STATE, null) ?: return null
        return runCatching {
            val plain = aead.decrypt(Base64.decode(stored, Base64.NO_WRAP), ASSOCIATED_DATA)
            AuthState.jsonDeserialize(String(plain, Charsets.UTF_8))
        }.getOrNull()
    }

    /**
     * 상태 전체(새 Refresh Token 포함)를 한 값으로 암호화해 동기 기록한다. 회전된 Refresh Token 은 이전 값이
     * 무효가 되므로 비동기 apply 로 미루지 않는다.
     */
    @SuppressLint("ApplySharedPref")
    fun write(state: AuthState) {
        val cipher = aead.encrypt(state.jsonSerializeString().toByteArray(Charsets.UTF_8), ASSOCIATED_DATA)
        prefs.edit().putString(KEY_STATE, Base64.encodeToString(cipher, Base64.NO_WRAP)).commit()
    }

    @SuppressLint("ApplySharedPref")
    fun clear() {
        prefs.edit().remove(KEY_STATE).commit()
    }

    private companion object {
        const val PREFS = "journey_auth"
        const val KEY_STATE = "auth_state"
        const val KEYSET_PREFS = "journey_auth_keyset"
        const val KEYSET_NAME = "auth_state_keyset"
        const val MASTER_KEY_URI = "android-keystore://journey_auth_master_key"
        val ASSOCIATED_DATA = "journey-android-auth-state".toByteArray(Charsets.UTF_8)
    }
}
