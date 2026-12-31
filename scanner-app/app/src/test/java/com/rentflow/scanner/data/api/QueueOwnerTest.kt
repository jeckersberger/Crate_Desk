package com.rentflow.scanner.data.api

import com.rentflow.scanner.data.preferences.AuthSnapshot
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.data.preferences.queueOwner
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import okhttp3.Interceptor
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.Response
import org.junit.Assert.*
import org.junit.Test
import java.io.IOException
import java.util.Base64

class QueueOwnerTest {
    private val owner = QueueOwner("tenant-a", "user-a")
    private fun token(claims: String) = "header." + Base64.getUrlEncoder().withoutPadding()
        .encodeToString(claims.toByteArray()) + ".signature"

    @Test
    fun ownerStaysStableAcrossTokenRefresh() {
        val first = token("""{"sub":"user-a","tenant_id":"tenant-a","iat":1}""")
        val refreshed = token("""{"sub":"user-a","tenant_id":"tenant-a","iat":2}""")
        assertEquals(owner, queueOwner(first, "tenant-a"))
        assertEquals(owner, queueOwner(refreshed, "tenant-a"))
        assertNull(queueOwner(refreshed, "tenant-b"))
        assertNull(queueOwner(null, "tenant-a"))
        assertNull(queueOwner("demo-access-token", "tenant-a"))
        assertNull(queueOwner(token("""{"tenant_id":"tenant-a"}"""), "tenant-a"))
    }

    @Test
    fun interceptorStopsAccountSwitchBetweenQueueReadAndHttp() {
        val tokens = mockk<TokenManager>()
        every { tokens.snapshot() } returns AuthSnapshot("test-b", "refresh-b", "tenant-b", QueueOwner("tenant-b", "user-b"))
        val chain = mockk<Interceptor.Chain>()
        every { chain.request() } returns Request.Builder().url("https://example.invalid/").tag(QueueOwner::class.java, owner).build()
        try {
            AuthInterceptor(tokens).intercept(chain)
            fail("Changed account must not send a queued request")
        } catch (_: IOException) { }
        verify(exactly = 0) { chain.proceed(any()) }
    }

    @Test
    fun loggedOutInterceptorDoesNotSendOwnedRequest() {
        val tokens = mockk<TokenManager>()
        every { tokens.snapshot() } returns AuthSnapshot(null, null, null, null)
        val chain = mockk<Interceptor.Chain>()
        every { chain.request() } returns Request.Builder().url("https://example.invalid/").tag(QueueOwner::class.java, owner).build()
        try {
            AuthInterceptor(tokens).intercept(chain)
            fail("Logout must stop a queued request")
        } catch (_: IOException) { }
        verify(exactly = 0) { chain.proceed(any()) }
    }

    @Test
    fun authenticatorDoesNotRetryOldAccountWithNewAccountsToken() {
        val tokens = mockk<TokenManager>()
        every { tokens.snapshot() } returns AuthSnapshot("test-b", "refresh-b", "tenant-b", QueueOwner("tenant-b", "user-b"))
        val request = Request.Builder().url("https://example.invalid/")
            .header("Authorization", "Bearer test-a").tag(QueueOwner::class.java, owner).build()
        val response = Response.Builder().request(request).protocol(Protocol.HTTP_1_1).code(401).message("Unauthorized").build()
        assertNull(TokenAuthenticator(tokens, mockk<SettingsDataStore>()).authenticate(null, response))
        verify(exactly = 0) { tokens.replaceTokensIfCurrent(any(), any(), any()) }
    }
}
