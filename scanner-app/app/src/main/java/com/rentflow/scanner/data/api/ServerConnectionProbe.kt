package com.rentflow.scanner.data.api

import com.google.gson.JsonParser
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import java.util.concurrent.TimeUnit
import javax.inject.Inject

/** Checks the public auth setup contract, without sending stored credentials. */
class ServerConnectionProbe internal constructor(private val client: OkHttpClient) {
    @Inject constructor() : this(OkHttpClient.Builder()
        .connectTimeout(5, TimeUnit.SECONDS)
        .readTimeout(5, TimeUnit.SECONDS)
        .callTimeout(5, TimeUnit.SECONDS)
        .followRedirects(false)
        .followSslRedirects(false)
        .build())

    fun check(serverUrl: String): Boolean {
        val base = serverUrl.trim().toHttpUrlOrNull() ?: return false
        // The shipping API client uses only the server origin, never a URL prefix.
        if (base.encodedPath != "/" || base.query != null || base.fragment != null ||
            base.username.isNotEmpty() || base.password.isNotEmpty() || !ServerAddress.isAllowed(base)) return false
        val request = Request.Builder().url(base.resolve("/api/v1/setup/status")!!).get().build()
        return try {
            client.newCall(request).execute().use { response ->
                if (response.code != 200 || response.body?.contentType()?.subtype != "json") return false
                val root = JsonParser.parseString(response.peekBody(65536).string()).asJsonObject
                val data = root.getAsJsonObject("data") ?: return false
                listOf("is_completed", "has_setup_state", "has_setup_token").all { key ->
                    val field = data.get(key)
                    field != null && field.isJsonPrimitive && field.asJsonPrimitive.isBoolean
                }
            }
        } catch (_: Exception) {
            false
        }
    }
}
