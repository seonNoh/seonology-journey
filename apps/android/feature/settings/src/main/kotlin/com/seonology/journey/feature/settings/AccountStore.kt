package com.seonology.journey.feature.settings

import android.content.Context
import androidx.core.content.edit
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import javax.inject.Inject
import javax.inject.Singleton

data class Account(val name: String, val username: String)

/** 인터넷이 없을 때도 누구로 로그인했는지 보여 주도록 이름만 저장한다. */
@Singleton
class AccountStore @Inject constructor(@ApplicationContext context: Context) {
    private val prefs = context.getSharedPreferences("journey_account", Context.MODE_PRIVATE)
    private val _account = MutableStateFlow(prefs.getString(KEY_NAME, null)?.let { Account(it, prefs.getString(KEY_USERNAME, null).orEmpty()) })
    val account: StateFlow<Account?> = _account.asStateFlow()

    fun save(account: Account) {
        prefs.edit { putString(KEY_NAME, account.name).putString(KEY_USERNAME, account.username) }
        _account.value = account
    }

    fun clear() {
        prefs.edit { clear() }
        _account.value = null
    }

    private companion object {
        const val KEY_NAME = "name"
        const val KEY_USERNAME = "username"
    }
}
