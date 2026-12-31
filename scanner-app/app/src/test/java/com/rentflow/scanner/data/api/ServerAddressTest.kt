package com.rentflow.scanner.data.api

import com.rentflow.scanner.data.preferences.*
import io.mockk.*
import kotlinx.coroutines.flow.flowOf
import okhttp3.*
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Test
import java.io.IOException

class ServerAddressTest {
    private val settings = mockk<SettingsDataStore>()

    @Test fun httpsIsAcceptedEverywhereAndPlainHttpOnlyInLocalNetworks() {
        listOf("https://firma.example", "http://10.0.0.5:8080", "http://172.16.0.1", "http://172.31.255.1", "http://192.168.1.20",
            "http://127.0.0.1", "http://169.254.1.1", "http://lager", "http://server.local", "http://nas.lan", "http://[fd00::1]", "http://[::1]")
            .forEach { assertTrue(it, ServerAddress.isAllowed(it.toHttpUrl())) }
        listOf("http://firma.example", "http://8.8.8.8", "http://172.32.0.1", "http://172.15.0.1", "http://192.169.1.1", "http://11.0.0.1",
            "http://134744072", "http://10.0.0.1.example", "http://local.example", "http://[2001:db8::1]")
            .forEach { assertFalse(it, ServerAddress.isAllowed(it.toHttpUrl())) }
    }

    @Test fun addressWithoutSchemeBecomesHttpsAndUnusableInputIsExplained() {
        assertEquals("https://firma.example", ServerAddress.normalize(" firma.example/ "))
        listOf("", "http://firma.example", "https://firma.example/pfad", "https://a:b@firma.example", "https://firma.example?x=1", "ftp://firma.example")
            .forEach { input -> assertTrue(input, runCatching { ServerAddress.normalize(input) }.exceptionOrNull() is IllegalArgumentException) }
    }

    @Test fun unchangedServerKeepsStoredSpellingBecauseDraftsAreBoundToIt() {
        assertEquals("https://Firma.example:443", ServerAddress.update("https://Firma.example:443/", "firma.example"))
        assertEquals("https://neu.example", ServerAddress.update("https://firma.example", "neu.example"))
    }

    @Test fun previouslySavedInsecureServerNeverReceivesTheToken() {
        every { settings.serverUrl } returns flowOf("http://firma.example")
        val client = OkHttpClient.Builder().addInterceptor(DynamicBaseUrlInterceptor(settings))
            .addInterceptor { error("Request must not continue to the authentication or the network") }.build()
        val failure = runCatching { client.newCall(Request.Builder().url("https://placeholder.invalid/api/v1/auth/me").build()).execute() }.exceptionOrNull()
        assertTrue(failure is IOException); assertEquals(ServerAddress.INSECURE, failure!!.message)
    }

    @Test fun networkFailuresAreReportedInGermanAndStayRetryableIoErrors() {
        fun message(cause: IOException) = runCatching {
            OkHttpClient.Builder().addInterceptor(ConnectionErrorInterceptor()).addInterceptor { throw cause }.build()
                .newCall(Request.Builder().url("https://fixture.invalid/").build()).execute()
        }.exceptionOrNull().also { assertTrue(it is IOException) }!!.message!!
        assertTrue(message(IOException("unexpected end of stream")).startsWith("Keine Verbindung"))
        assertTrue(message(java.net.SocketTimeoutException("timeout")).contains("antwortet nicht"))
        assertTrue(message(javax.net.ssl.SSLHandshakeException("x")).contains("Zertifikat"))
    }

    private val owner = QueueOwner("tenant", "user")
    private val snapshot = AuthSnapshot("access", "refresh", "tenant", owner)
    private val tokens = mockk<TokenManager>(relaxed = true).also { every { it.snapshot() } returns snapshot }
    private fun refresh(server: String = "https://firma.example", answer: (Interceptor.Chain) -> Response): Request? {
        every { settings.serverUrl } returns flowOf(server)
        val request = Request.Builder().url("https://firma.example/api/v1/scanner/bulk").header("Authorization", "Bearer access").build()
        val unauthorized = Response.Builder().request(request).protocol(Protocol.HTTP_1_1).code(401).message("x").build()
        return TokenAuthenticator(tokens, settings, OkHttpClient.Builder().addInterceptor { answer(it) }.build()).authenticate(null, unauthorized)
    }
    private fun status(code: Int): (Interceptor.Chain) -> Response = { chain ->
        Response.Builder().request(chain.request()).protocol(Protocol.HTTP_1_1).code(code).message("x").body("{}".toResponseBody("application/json".toMediaType())).build()
    }

    @Test fun expiredLoginWithoutNetworkKeepsAccountSoQueuedBookingsStaySendable() {
        assertNull(refresh { throw IOException("offline") })
        listOf(429, 500, 502, 503).forEach { assertNull(refresh(answer = status(it))) }
        verify(exactly = 0) { tokens.clearTokensIfCurrent(any()) }
    }

    @Test fun rejectedRefreshEndsTheLogin() {
        assertNull(refresh(answer = status(401)))
        verify(exactly = 1) { tokens.clearTokensIfCurrent(snapshot) }
    }

    @Test fun refreshTokenIsNotSentToInsecureServer() {
        assertNull(refresh("http://firma.example") { error("Refresh token left the device") })
        verify(exactly = 0) { tokens.clearTokensIfCurrent(any()) }
    }
}
