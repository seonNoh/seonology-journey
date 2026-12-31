package com.seonology.journey.feature.settings

import android.annotation.SuppressLint
import android.app.LocaleManager
import android.content.Context
import android.content.res.Configuration
import android.os.Build
import android.os.LocaleList
import androidx.core.content.edit
import java.util.Locale

/** 앱의 언어. 고르기 전에는 휴대폰의 언어를 따르고, 한국어와 일본어가 아니면 한국어로 표시한다. */
enum class AppLanguage(val tag: String) {
    KOREAN("ko"),
    JAPANESE("ja"),
    ;

    /** 그 언어로 쓴 이름. 읽을 수 없는 언어로 바뀌어도 되돌릴 수 있게 한다. */
    val label: String get() = Locale.forLanguageTag(tag).let { it.getDisplayLanguage(it) }

    companion object {
        private const val PREFS = "journey_ui"
        private const val KEY = "language"

        fun of(locale: Locale): AppLanguage = entries.find { it.tag == locale.language } ?: KOREAN

        /**
         * 안드로이드 13 이상은 시스템의 「앱 언어」에 저장되고 화면이 저절로 다시 만들어진다.
         * 12에서는 [wrap]이 읽을 값을 저장하고 true를 돌려준다. 부른 쪽에서 화면을 다시 만들어야 한다.
         */
        fun apply(context: Context, language: AppLanguage): Boolean {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                context.getSystemService(LocaleManager::class.java).applicationLocales = LocaleList.forLanguageTags(language.tag)
                return false
            }
            context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit(commit = true) { putString(KEY, language.tag) }
            return true
        }

        /** 안드로이드 12에서 고른 언어를 적용한다. `Application`과 `MainActivity`의 `attachBaseContext`에서 부른다. */
        @SuppressLint("AppBundleLocaleChanges") // `:app`이 AAB를 언어별로 나누지 않는다.
        fun wrap(base: Context): Context {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) return base
            val tag = base.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString(KEY, null) ?: return base
            return base.createConfigurationContext(Configuration(base.resources.configuration).apply { setLocale(Locale.forLanguageTag(tag)) })
        }
    }
}
