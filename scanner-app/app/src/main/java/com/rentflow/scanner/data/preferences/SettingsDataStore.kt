package com.rentflow.scanner.data.preferences

import android.content.Context
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.intPreferencesKey
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import com.rentflow.scanner.i18n.AppLanguage
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import javax.inject.Inject
import javax.inject.Singleton

private val Context.dataStore: DataStore<Preferences> by preferencesDataStore(name = "settings")

@Singleton
class SettingsDataStore @Inject constructor(
    @ApplicationContext private val context: Context,
) {
    val serverUrl: Flow<String> = context.dataStore.data.map { it[KEY_SERVER_URL] ?: DEFAULT_SERVER_URL }
    val tenantSlug: Flow<String> = context.dataStore.data.map { it[KEY_TENANT_SLUG] ?: "" }
    val scanMode: Flow<String> = context.dataStore.data.map { it[KEY_SCAN_MODE] ?: SCAN_MODE_BARCODE }
    val logoutTimeoutMinutes: Flow<Int> = context.dataStore.data.map { it[KEY_LOGOUT_TIMEOUT] ?: DEFAULT_LOGOUT_TIMEOUT_MINUTES }

    val appearance: Flow<String?> = context.dataStore.data.map { it[KEY_APPEARANCE] }

    suspend fun setAppearance(value: String) {
        context.dataStore.edit { it[KEY_APPEARANCE] = value }
    }

    suspend fun setServerUrl(url: String) {
        context.dataStore.edit { it[KEY_SERVER_URL] = url }
    }

    suspend fun setTenantSlug(slug: String) {
        context.dataStore.edit { it[KEY_TENANT_SLUG] = slug.trim() }
    }

    /** Hands the language of an older app version over to AppCompat exactly once; null when there is nothing to do. */
    suspend fun takeLanguage(updated: Boolean): String? {
        if (context.dataStore.data.first()[KEY_LANGUAGE_MOVED] == true) return null
        var language: String? = null
        context.dataStore.edit {
            language = AppLanguage.beforeAppCompat(it[KEY_LANGUAGE], updated)
            it.remove(KEY_LANGUAGE)
            it[KEY_LANGUAGE_MOVED] = true
        }
        return language
    }

    suspend fun setScanMode(mode: String) {
        context.dataStore.edit { it[KEY_SCAN_MODE] = mode }
    }

    suspend fun setLogoutTimeout(minutes: Int) {
        context.dataStore.edit { it[KEY_LOGOUT_TIMEOUT] = minutes }
    }

    companion object {
        const val DEFAULT_SERVER_URL = ""
        const val SCAN_MODE_BARCODE = "barcode"
        const val SCAN_MODE_RFID = "rfid"
        const val DEFAULT_LOGOUT_TIMEOUT_MINUTES = 60
        private val KEY_SERVER_URL = stringPreferencesKey("server_url")
        private val KEY_TENANT_SLUG = stringPreferencesKey("tenant_slug")
        private val KEY_LANGUAGE = stringPreferencesKey("language")
        private val KEY_LANGUAGE_MOVED = booleanPreferencesKey("language_moved")
        private val KEY_APPEARANCE = stringPreferencesKey("appearance")
        private val KEY_SCAN_MODE = stringPreferencesKey("scan_mode")
        private val KEY_LOGOUT_TIMEOUT = intPreferencesKey("logout_timeout_minutes")
    }
}
