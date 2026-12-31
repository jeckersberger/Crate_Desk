package com.rentflow.scanner.data.api

import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import java.io.IOException
import okhttp3.Interceptor
import okhttp3.Response
import javax.inject.Inject

class AuthInterceptor @Inject constructor(
    private val tokenManager: TokenManager,
) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val snapshot = tokenManager.snapshot()
        val expectedOwner = chain.request().tag(QueueOwner::class.java)
        if (expectedOwner != null && expectedOwner != snapshot.owner) {
            throw IOException(text(R.string.account_has_changed_saved_action_not))
        }
        val request = chain.request().newBuilder().tag(QueueOwner::class.java, expectedOwner ?: snapshot.owner)
        // The strings of the app name their own language, so messages of the server match the screen.
        request.header("Accept-Language", text(R.string.language_code))
        snapshot.accessToken?.let {
            request.header("Authorization", "Bearer $it")
        }
        (snapshot.owner?.tenantId ?: snapshot.tenantId)?.let {
            request.header("X-Tenant-ID", it)
        }
        return chain.proceed(request.build())
    }
}
