package com.rentflow.scanner.data.api

import com.google.gson.Gson
import com.google.gson.reflect.TypeToken
import com.rentflow.scanner.data.preferences.AuthSnapshot
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.data.repository.AuthRepository
import io.mockk.*
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.test.runTest
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.time.Instant
import java.util.Base64
import java.util.UUID

class AuthWireTest {
    private val gson = Gson()
    private val tenant = UUID.randomUUID().toString()
    private val user = UUID.randomUUID().toString()
    private val owner = QueueOwner(tenant, user)
    private val api = mockk<AuthApi>()
    private val tokens = mockk<TokenManager>(relaxed = true)
    private val repository = AuthRepository(api, tokens)

    private fun jwt(tenantId: String = tenant, expires: Long = Instant.now().epochSecond + 3600): String {
        val claims = """{"sub":"$user","tenant_id":"$tenantId","exp":$expires}"""
        return "eyJhbGciOiJSUzI1NiJ9." + Base64.getUrlEncoder().withoutPadding().encodeToString(claims.toByteArray()) + ".fixture-signature"
    }
    private fun userJson(tenantId: String = tenant) = """{"id":"$user","tenant_id":"$tenantId","email":"fixture@example.invalid","first_name":"Test","last_name":"Admin","role":"admin"}"""
    private fun loginJson(access: String = jwt()) = """{"data":{"tokens":{"access_token":"$access","refresh_token":"opaque-refresh","expires_at":"2026-12-31T00:00:00Z"},"user":${userJson()}}}"""
    private fun loginResponse(json: String): ApiResponse<LoginResponse> = gson.fromJson(json, object : TypeToken<ApiResponse<LoginResponse>>() {}.type)

    @Test fun loginUsesTenantSlugAndNestedTokensEvenForFormerDemoCredentials() = runTest {
        val access = jwt()
        coEvery { api.login(any()) } returns Response.success(loginResponse(loginJson(access)))
        assertTrue(repository.login("test@rentflow.de", "test1234", "fixture-company").isSuccess)
        coVerify(exactly = 1) { api.login(LoginRequest("test@rentflow.de", "test1234", "fixture-company")) }
        verify(exactly = 1) { tokens.saveTokens(access, "opaque-refresh", tenant) }
        val wire = gson.toJsonTree(LoginRequest("email", "password", "fixture-company")).asJsonObject
        assertEquals("fixture-company", wire.get("tenant_slug").asString)
    }

    @Test fun qrUsesSameNestedContractAndMeNormalizesSingleRole() = runTest {
        coEvery { api.qrLogin(QrLoginRequest("one-time-fixture")) } returns Response.success(loginResponse(loginJson()))
        assertTrue(repository.qrLogin("one-time-fixture").isSuccess)
        val me = gson.fromJson(userJson(), LoginUser::class.java)
        coEvery { api.me() } returns Response.success(ApiResponse(me, null))
        every { tokens.currentOwner() } returns owner
        val actual = repository.getCurrentUser().getOrThrow()
        assertEquals(listOf("admin"), actual.roles)
        assertEquals(tenant, actual.tenantId)
        assertEquals("Test Admin", actual.displayName)
    }

    @Test fun malformedOrMismatchedCredentialsNeverReplaceExistingTokens() = runTest {
        val valid = loginJson()
        val invalid = listOf(
            """{"data":{"user":${userJson()}}}""",
            """{"data":{"tokens":{"refresh_token":"refresh"},"user":${userJson()}}}""",
            """{"data":{"tokens":{"access_token":"${jwt()}","refresh_token":"refresh"}}}""",
            valid.replace("opaque-refresh", ""),
            valid.replace("\"tenant_id\":\"$tenant\"", "\"tenant_id\":null"),
            valid.replace("\"role\":\"admin\"", "\"role\":null"),
            loginJson(jwt(UUID.randomUUID().toString())),
            loginJson(jwt(expires = 1)),
            """{"data":{"access_token":"${jwt()}","refresh_token":"refresh","user":${userJson()}}}""",
        )
        for (json in invalid) {
            coEvery { api.login(any()) } returns Response.success(loginResponse(json))
            assertTrue(repository.login("fixture@example.invalid", "password", "company").isFailure)
        }
        verify(exactly = 0) { tokens.saveTokens(any(), any(), any()) }
        verify(exactly = 0) { tokens.clearTokens() }
    }

    @Test fun missingCompanyDoesNotSendLoginAndStructuredErrorsRemainAvailable() = runTest {
        assertTrue(repository.login("email", "password", " ").isFailure)
        coVerify(exactly = 0) { api.login(any()) }
        val error = """{"error":{"code":"ACCOUNT_LOCKED","message":"Konto gesperrt","details":{"retry_after":60}}}"""
        coEvery { api.login(any()) } returns Response.error(403, error.toResponseBody("application/json".toMediaType()))
        val failure = repository.login("email", "password", "company").exceptionOrNull() as AuthFailure
        assertEquals("ACCOUNT_LOCKED", failure.code)
        assertEquals("Konto gesperrt", failure.message)
        assertEquals(60, failure.details!!.asJsonObject.getAsJsonObject("details").get("retry_after").asInt)
    }

    @Test fun refreshParsesFlatTokensAndUsesOwnerCas() {
        val old = jwt(expires = Instant.now().epochSecond + 60)
        val fresh = jwt()
        val snapshot = AuthSnapshot(old, "old-refresh", tenant, owner)
        every { tokens.snapshot() } returns snapshot
        every { tokens.replaceTokensIfCurrent(snapshot, fresh, "new-refresh") } returns true
        val settings = mockk<SettingsDataStore>()
        every { settings.serverUrl } returns flowOf("https://fixture.invalid")
        val client = OkHttpClient.Builder().addInterceptor { chain ->
            assertEquals("/api/v1/auth/refresh", chain.request().url.encodedPath)
            val body = okio.Buffer(); chain.request().body!!.writeTo(body)
            assertEquals("old-refresh", gson.fromJson(body.readUtf8(), RefreshRequest::class.java).refresh_token)
            okhttp3.Response.Builder().request(chain.request()).protocol(Protocol.HTTP_1_1).code(200).message("OK")
                .body("""{"data":{"access_token":"$fresh","refresh_token":"new-refresh"}}""".toResponseBody("application/json".toMediaType())).build()
        }.build()
        val request = Request.Builder().url("https://fixture.invalid/api/v1/auth/me").header("Authorization", "Bearer $old").tag(QueueOwner::class.java, owner).build()
        val unauthorized = okhttp3.Response.Builder().request(request).protocol(Protocol.HTTP_1_1).code(401).message("Unauthorized").build()
        val result = TokenAuthenticator(tokens, settings, client).authenticate(null, unauthorized)
        assertEquals("Bearer $fresh", result!!.header("Authorization"))
        verify(exactly = 1) { tokens.replaceTokensIfCurrent(snapshot, fresh, "new-refresh") }
        verify(exactly = 0) { tokens.clearTokensIfCurrent(any()) }
        every { tokens.replaceTokensIfCurrent(snapshot, fresh, "new-refresh") } returns false
        assertNull(TokenAuthenticator(tokens, settings, client).authenticate(null, unauthorized))
    }

    @Test fun refreshRejectsMissingTokensAndDifferentOwnerBeforeCas() {
        val snapshot = AuthSnapshot(jwt(), "old-refresh", tenant, owner)
        every { tokens.snapshot() } returns snapshot
        val settings = mockk<SettingsDataStore>()
        every { settings.serverUrl } returns flowOf("https://fixture.invalid")
        for (data in listOf("{}", """{"access_token":"${jwt(UUID.randomUUID().toString())}","refresh_token":"new-refresh"}""")) {
            val client = OkHttpClient.Builder().addInterceptor { chain ->
                okhttp3.Response.Builder().request(chain.request()).protocol(Protocol.HTTP_1_1).code(200).message("OK")
                    .body("""{"data":$data}""".toResponseBody("application/json".toMediaType())).build()
            }.build()
            val request = Request.Builder().url("https://fixture.invalid/api/v1/auth/me").header("Authorization", "Bearer ${snapshot.accessToken}").tag(QueueOwner::class.java, owner).build()
            val response = okhttp3.Response.Builder().request(request).protocol(Protocol.HTTP_1_1).code(401).message("Unauthorized").build()
            assertNull(TokenAuthenticator(tokens, settings, client).authenticate(null, response))
        }
        verify(exactly = 0) { tokens.replaceTokensIfCurrent(any(), any(), any()) }
        verify(exactly = 2) { tokens.clearTokensIfCurrent(snapshot) }
    }
}
