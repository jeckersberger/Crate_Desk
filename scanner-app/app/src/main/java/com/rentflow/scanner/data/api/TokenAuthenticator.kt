package com.rentflow.scanner.data.api

import com.google.gson.Gson
import com.google.gson.reflect.TypeToken
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import java.io.IOException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import okhttp3.*
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody

class TokenAuthenticator(
    private val tokenManager: TokenManager,
    private val settingsDataStore: SettingsDataStore,
    private val refreshClient: OkHttpClient = OkHttpClient.Builder().followRedirects(false).followSslRedirects(false).build(),
) : Authenticator {
    private val gson = Gson()
    private val lock = Any()

    override fun authenticate(route: Route?, response: Response): Request? {
        // Don't retry if already failed 3 times
        if (responseCount(response) >= 3) {
            return null
        }

        synchronized(lock) {
            val snapshot = tokenManager.snapshot()
            val expected = snapshot.owner ?: return null
            val owner = response.request.tag(QueueOwner::class.java)
            if (owner != null && snapshot.owner != owner) return null
            val frozenServer = response.request.tag(RfidServer::class.java)
            if (frozenServer != null && runBlocking { settingsDataStore.serverUrl.first().trimEnd('/') } != frozenServer.url) return null
            val refreshToken = snapshot.refreshToken ?: return null
            // Check if another thread already refreshed
            val currentToken = snapshot.accessToken
            val requestToken = response.request.header("Authorization")?.removePrefix("Bearer ")
            if (currentToken != null && currentToken != requestToken) {
                return response.request.newBuilder()
                    .header("Authorization", "Bearer $currentToken")
                    .build()
            }

            // Refresh the token
            return try {
                val refreshBody = gson.toJson(RefreshRequest(refreshToken))
                    .toRequestBody("application/json".toMediaType())
                val server = (frozenServer?.url ?: runBlocking { settingsDataStore.serverUrl.first() }).trim().toHttpUrlOrNull()
                if (server == null || !ServerAddress.isAllowed(server)) return null
                val refreshRequest = Request.Builder()
                    .url(requireNotNull(server.resolve("/api/v1/auth/refresh")))
                    .post(refreshBody)
                    .build()

                refreshClient.newCall(refreshRequest).execute().use { refreshed ->
                    if (!refreshed.isSuccessful) {
                        // Only an explicit rejection ends the login. Gateway errors and rate limits do not
                        // prove that the refresh token is invalid; the next request simply tries again.
                        if (refreshed.code in REJECTED_REFRESH) tokenManager.clearTokensIfCurrent(snapshot)
                        return null
                    }
                    val type = object : TypeToken<ApiResponse<AuthTokens>>() {}.type
                    val parsed = gson.fromJson<ApiResponse<AuthTokens>>(refreshed.body?.string(), type)
                    val tokens = parsed?.data?.validate(expected) ?: error(text(R.string.refresh_token_missing))
                    if (!tokenManager.replaceTokensIfCurrent(snapshot, tokens.access, tokens.refresh)) return null
                    response.request.newBuilder().header("Authorization", "Bearer ${tokens.access}").build()
                }
            } catch (_: IOException) {
                // No answer (dead spot, timeout): stay logged in so offline work can continue.
                null
            } catch (_: Exception) {
                // Conversion errors can include token response content; never log them.
                tokenManager.clearTokensIfCurrent(snapshot)
                null
            }
        }
    }

    private fun responseCount(response: Response): Int {
        var count = 1
        var prior = response.priorResponse
        while (prior != null) {
            count++
            prior = prior.priorResponse
        }
        return count
    }

    private companion object {
        val REJECTED_REFRESH = setOf(400, 401, 403)
    }
}
