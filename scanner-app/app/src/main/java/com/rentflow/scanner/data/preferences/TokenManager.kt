package com.rentflow.scanner.data.preferences

import android.content.Context
import android.content.SharedPreferences
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow

@Singleton
class TokenManager @Inject constructor(
    @ApplicationContext context: Context,
) {
    // A lost or replaced device key makes the file unreadable. Then only a new login is needed.
    private val prefs: SharedPreferences = try { open(context) } catch (_: Exception) {
        context.deleteSharedPreferences("rentflow_tokens")
        open(context)
    }

    private fun open(context: Context): SharedPreferences = EncryptedSharedPreferences.create(
        context,
        "rentflow_tokens",
        MasterKey.Builder(context).setKeyScheme(MasterKey.KeyScheme.AES256_GCM).build(),
        EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
        EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM,
    )

    private val _ownerFlow = MutableStateFlow(queueOwner(getAccessToken(), getTenantId()))
    val ownerFlow = _ownerFlow.asStateFlow()

    fun getAccessToken(): String? = prefs.getString(KEY_ACCESS_TOKEN, null)
    fun getRefreshToken(): String? = prefs.getString(KEY_REFRESH_TOKEN, null)
    fun getTenantId(): String? = prefs.getString(KEY_TENANT_ID, null)

    @Synchronized
    fun snapshot(): AuthSnapshot {
        val access = getAccessToken()
        val tenant = getTenantId()
        return AuthSnapshot(access, getRefreshToken(), tenant, queueOwner(access, tenant))
    }

    fun currentOwner(): QueueOwner? = snapshot().owner

    @Synchronized
    fun replaceTokensIfCurrent(expected: AuthSnapshot, access: String, refresh: String): Boolean {
        if (snapshot() != expected || queueOwner(access, expected.tenantId) != expected.owner) return false
        saveTokens(access, refresh, expected.tenantId ?: expected.owner?.tenantId.orEmpty())
        return true
    }

    @Synchronized
    fun clearTokensIfCurrent(expected: AuthSnapshot) {
        if (snapshot() == expected) clearTokens()
    }

    @Synchronized
    fun saveTokens(accessToken: String, refreshToken: String, tenantId: String) {
        prefs.edit()
            .putString(KEY_ACCESS_TOKEN, accessToken)
            .putString(KEY_REFRESH_TOKEN, refreshToken)
            .putString(KEY_TENANT_ID, tenantId)
            .apply()
        _ownerFlow.value = queueOwner(accessToken, tenantId)
    }

    @Synchronized
    fun clearTokens() {
        prefs.edit().clear().apply()
        _ownerFlow.value = null
    }

    fun hasTokens(): Boolean = getAccessToken() != null

    companion object {
        private const val KEY_ACCESS_TOKEN = "access_token"
        private const val KEY_REFRESH_TOKEN = "refresh_token"
        private const val KEY_TENANT_ID = "tenant_id"
    }
}
