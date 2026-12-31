package com.rentflow.scanner.data.api

import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.i18n.text
import java.io.IOException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.Interceptor
import okhttp3.Response

/** Runs before [AuthInterceptor], so no credential is attached to an address that is not allowed. */
class DynamicBaseUrlInterceptor(
    private val settingsDataStore: SettingsDataStore,
) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val request = chain.request()
        val serverUrl = runBlocking { settingsDataStore.serverUrl.first() }
        request.tag(RfidServer::class.java)?.let {
            if (serverUrl.trimEnd('/') != it.url) throw IOException(text(R.string.server_changed_assignment_not_sent))
        }
        if (serverUrl.isBlank()) throw IOException(text(R.string.server_address_missing))
        val baseHttpUrl = serverUrl.trim().trimEnd('/').toHttpUrlOrNull() ?: throw IOException(text(R.string.server_address_invalid))
        if (!ServerAddress.isAllowed(baseHttpUrl)) throw IOException(ServerAddress.INSECURE)
        val newUrl = request.url.newBuilder()
            .scheme(baseHttpUrl.scheme)
            .host(baseHttpUrl.host)
            .port(baseHttpUrl.port)
            .build()

        return chain.proceed(request.newBuilder().url(newUrl).build())
    }
}
