package com.seonology.journey.feature.settings

import android.content.Context
import androidx.core.content.edit
import com.seonology.journey.api.model.UserSettings
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.UserSettingsDao
import com.seonology.journey.core.database.UserSettingsRow
import com.seonology.journey.core.model.FieldMerge
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.Edits
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import java.time.LocalTime
import java.time.format.DateTimeFormatter
import javax.inject.Inject
import javax.inject.Singleton

enum class ThemeMode(val value: String) {
    SYSTEM("system"),
    LIGHT("light"),
    DARK("dark"),
    ;

    companion object {
        /** 1.15.1은 대문자(`DARK`)로 저장했다. */
        fun of(value: String?): ThemeMode? = entries.find { it.value.equals(value, ignoreCase = true) }
    }
}

/** 계정에 저장한 알림 설정 */
data class NotifySettings(val kinds: Map<String, Boolean> = emptyMap(), val quietFrom: String? = null, val quietTo: String? = null) {
    fun on(kind: String) = kinds[kind] != false
    val quiet: Boolean get() = quietFrom != null && quietTo != null
}

/**
 * 화면 모드, 금액 숨김, 가계부 잠금, 알림 설정. 계정의 설정(`user_settings`)을 따르고, 받기 전에는 휴대폰에 남긴 값(`journey_ui`)을 쓴다.
 * 앞의 세 값은 휴대폰에도 남겨, 앱을 켤 때 다른 모드로 깜빡이거나 숨긴 금액과 잠근 가계부가 잠깐 보이지 않게 한다.
 */
@Singleton
class UserPreferences internal constructor(
    context: Context,
    private val dao: UserSettingsDao,
    private val outbox: OutboxDao,
    private val engine: SyncEngine,
    private val trigger: SyncTrigger,
    scope: CoroutineScope,
) {
    @Inject
    constructor(@ApplicationContext context: Context, dao: UserSettingsDao, outbox: OutboxDao, engine: SyncEngine, trigger: SyncTrigger) :
        this(context, dao, outbox, engine, trigger, CoroutineScope(SupervisorJob() + Dispatchers.IO))

    private data class Local(val theme: ThemeMode, val hideAmounts: Boolean, val ledgerLock: Boolean)

    private val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
    private val local = MutableStateFlow(
        Local(
            ThemeMode.of(prefs.getString(KEY_THEME, null)) ?: ThemeMode.SYSTEM,
            hideAmounts = prefs.getBoolean(KEY_HIDE, false),
            ledgerLock = prefs.getBoolean(KEY_LOCK, false),
        ),
    )
    private val lock = Mutex()

    private val settings = dao.observe().map { row -> row?.let(::parse) }

    val theme: StateFlow<ThemeMode> = combine(settings, local) { saved, own -> saved?.let { ThemeMode.of(it.theme.value) } ?: own.theme }
        .stateIn(scope, SharingStarted.Eagerly, local.value.theme)

    val hideAmounts: StateFlow<Boolean> = combine(settings, local) { saved, own -> saved?.hideAmounts ?: own.hideAmounts }
        .stateIn(scope, SharingStarted.Eagerly, local.value.hideAmounts)

    /** 가계부를 열 때 생체 인증이나 화면 잠금을 요구하는지 */
    val ledgerLock: StateFlow<Boolean> = combine(settings, local) { saved, own -> saved?.ledgerLock ?: own.ledgerLock }
        .stateIn(scope, SharingStarted.Eagerly, local.value.ledgerLock)

    /** 계정의 설정을 아직 받지 못했으면 null이다. 그동안은 고칠 수 없다. */
    val notify: StateFlow<NotifySettings?> = settings.map { it?.let { saved -> NotifySettings(saved.notify, saved.quietFrom, saved.quietTo) } }
        .stateIn(scope, SharingStarted.Eagerly, null)

    init {
        scope.launch { dao.observe().collect { row -> if (row != null) received() } }
        scope.launch { outbox.observeProblems().collect { problems -> problems.filter { it.entity == Entities.USER_SETTINGS }.forEach { settle(it) } } }
    }

    suspend fun setTheme(mode: ThemeMode) = save("theme" to JsonPrimitive(mode.value))
    suspend fun setHideAmounts(hide: Boolean) = save("hide_amounts" to JsonPrimitive(hide))
    suspend fun setLedgerLock(on: Boolean) = save("ledger_lock" to JsonPrimitive(on))

    /** 서버가 이 사람에게 보낼 문구의 언어. 화면의 언어는 [AppLanguage]가 바꾼다. */
    suspend fun setLocale(language: AppLanguage) = save("locale" to JsonPrimitive(language.tag))

    /** 서버는 `notify`를 통째로 바꾸므로 다른 종류의 값을 함께 보낸다. */
    suspend fun setNotify(kind: String, on: Boolean) = lock.withLock {
        val row = dao.observe().first() ?: return@withLock
        val kinds = (parse(row) ?: return@withLock).notify + (kind to on)
        send(row, JsonObject(mapOf("notify" to JsonObject(kinds.mapValues { JsonPrimitive(it.value) }))))
    }

    /** 둘 다 null이면 조용한 시간을 끈다. */
    suspend fun setQuiet(from: LocalTime?, to: LocalTime?) = save("quiet_from" to time(from), "quiet_to" to time(to))

    /** 로그아웃한 뒤에 부른다. 화면 모드, 금액 숨김, 가계부 잠금은 휴대폰의 설정으로 남긴다. */
    fun forgetUnsent() = prefs.edit(commit = true) { remove(KEY_UNSENT) }

    private fun time(value: LocalTime?) = value?.let { JsonPrimitive(it.format(HOUR_MINUTE)) } ?: JsonNull

    private suspend fun save(vararg fields: Pair<String, JsonElement>) = lock.withLock {
        val body = JsonObject(mapOf(*fields))
        keep(body)
        // 새 앱에서 직접 고른 화면 모드는 1.15.1에서 옮길 값이 아니다.
        if ("theme" in body) prefs.edit(commit = true) { putBoolean(KEY_MOVED, true) }
        val row = dao.observe().first()
        // 처음 받기 전에 고친 값은 모아 두었다가 설정을 받으면 보낸다.
        if (row != null) send(row, body) else prefs.edit(commit = true) { putString(KEY_UNSENT, FieldMerge.overlay(unsent(), body).toString()) }
    }

    private suspend fun send(row: UserSettingsRow, fields: JsonObject) {
        engine.save(Edits.updateSettings(row.id, fields))
        trigger.request()
    }

    private suspend fun received() = lock.withLock {
        // 순서를 기다리는 사이에 설정을 고쳤을 수 있으므로 잠근 뒤에 다시 읽는다.
        val row = dao.observe().first() ?: return@withLock
        val saved = parse(row) ?: return@withLock
        var pending = unsent()
        if (!prefs.getBoolean(KEY_MOVED, false)) {
            // 1.15.1은 화면 모드를 휴대폰에만 저장했다. 계정의 값이 아직 기본값이면 휴대폰의 값을 계정으로 옮긴다.
            val own = ThemeMode.of(prefs.getString(KEY_THEME, null))
            if (own != null && own != ThemeMode.SYSTEM && saved.theme == UserSettings.Theme.SYSTEM && "theme" !in pending) {
                pending = FieldMerge.overlay(pending, JsonObject(mapOf("theme" to JsonPrimitive(own.value))))
            }
            prefs.edit(commit = true) { putBoolean(KEY_MOVED, true) }
        }
        if (pending.isEmpty()) {
            keep(ApiJson.parseToJsonElement(row.payload).jsonObject)
        } else {
            send(row, pending)
            prefs.edit(commit = true) { remove(KEY_UNSENT) }
        }
    }

    /** 두 기기에서 함께 고친 설정은 값을 고르게 하지 않고 나중에 누른 쪽을 쓴다. 서버가 거절한 값은 버린다. */
    private suspend fun settle(entry: OutboxEntry) = lock.withLock {
        if (outbox.forEntity(entry.entityId).none { it.opId == entry.opId && it.state == entry.state }) return@withLock
        if (entry.state == OutboxEntry.CONFLICT) {
            engine.choose(entry.opId, entry.entityId, keepMine = true)
            trigger.request()
        } else {
            engine.discard(entry.opId, entry.entityId)
        }
    }

    private fun keep(fields: JsonObject) {
        val theme = ThemeMode.of((fields["theme"] as? JsonPrimitive)?.content) ?: local.value.theme
        val hide = fields.flag("hide_amounts") ?: local.value.hideAmounts
        val ledgerLock = fields.flag("ledger_lock") ?: local.value.ledgerLock
        prefs.edit {
            putString(KEY_THEME, theme.value)
            putBoolean(KEY_HIDE, hide)
            putBoolean(KEY_LOCK, ledgerLock)
        }
        local.value = Local(theme, hide, ledgerLock)
    }

    private fun JsonObject.flag(key: String): Boolean? = (this[key] as? JsonPrimitive)?.content?.toBooleanStrictOrNull()

    private fun unsent(): JsonObject = prefs.getString(KEY_UNSENT, null)?.let { ApiJson.parseToJsonElement(it).jsonObject } ?: JsonObject(emptyMap())

    private fun parse(row: UserSettingsRow): UserSettings? = runCatching { ApiJson.decodeFromString<UserSettings>(row.payload) }.getOrNull()

    private companion object {
        /** 이름과 키 `theme_mode`는 1.15.1과 같다. */
        const val PREFS = "journey_ui"
        const val KEY_THEME = "theme_mode"
        const val KEY_HIDE = "hide_amounts"
        const val KEY_LOCK = "ledger_lock"
        const val KEY_UNSENT = "unsent"
        const val KEY_MOVED = "theme_moved"
        val HOUR_MINUTE: DateTimeFormatter = DateTimeFormatter.ofPattern("HH:mm")
    }
}
