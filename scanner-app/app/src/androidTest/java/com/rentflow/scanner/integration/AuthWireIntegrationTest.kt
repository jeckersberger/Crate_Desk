package com.rentflow.scanner.integration

import android.os.Bundle
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.google.gson.JsonParser
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.preferences.QueueOwner
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith
import retrofit2.Response
import retrofit2.Retrofit
import retrofit2.converter.gson.GsonConverterFactory
import java.io.File
import java.util.concurrent.TimeUnit

/** Uses shipping auth DTOs/validation without accessing TokenManager, Room or settings. */
@RunWith(AndroidJUnit4::class)
class AuthWireIntegrationTest {
    @Test
    fun authenticatesReadsUserRefreshesAndReadsAgain() = runBlocking {
        val args = InstrumentationRegistry.getArguments()
        assumeTrue(args.getString("authIntegration") == "true")
        var bearer: String? = null
        val client = OkHttpClient.Builder().followRedirects(false).followSslRedirects(false)
            .callTimeout(30, TimeUnit.SECONDS).addInterceptor { chain ->
                val request = chain.request().newBuilder()
                bearer?.let { request.header("Authorization", "Bearer $it") }
                chain.proceed(request.build())
            }.build()
        try {
            val path = args.getString("authConfigFile") ?: error("Missing private configuration")
            val config = File(path).reader().use { JsonParser.parseReader(it).asJsonObject }
            fun field(name: String) = config.get(name)?.asString?.takeIf { it.isNotBlank() } ?: error("Missing test field")
            val api = Retrofit.Builder().baseUrl(field("baseUrl").trimEnd('/') + "/")
                .client(client).addConverterFactory(GsonConverterFactory.create()).build().create(AuthApi::class.java)
            val expected = QueueOwner(field("tenantId"), field("userId"))
            val expectedRole = field("role")
            val login = data(api.login(LoginRequest(field("email"), field("password"), field("tenantSlug"))))
            val user = login.user?.toDomainUser() ?: error("Login user missing")
            assertTrue("Login identity mismatch", user.id == expected.userId && user.tenantId == expected.tenantId && expectedRole in user.roles)
            val issued = login.tokens?.validate(expected) ?: error("Login tokens missing")
            bearer = issued.access
            val before = data(api.me()).toDomainUser()
            assertTrue("Authenticated user mismatch", before.id == expected.userId && before.tenantId == expected.tenantId && expectedRole in before.roles)
            val refreshed = data(api.refresh(RefreshRequest(issued.refresh))).validate(expected)
            assertTrue("Refresh did not rotate its opaque token", refreshed.refresh != issued.refresh)
            bearer = refreshed.access
            val after = data(api.me()).toDomainUser()
            assertTrue("Refreshed identity mismatch", after.id == expected.userId && after.tenantId == expected.tenantId && expectedRole in after.roles)
            InstrumentationRegistry.getInstrumentation().sendStatus(0, Bundle().apply {
                putString("auth_integration_stage", "login_me_refresh_me_verified")
            })
        } catch (error: AssertionError) {
            throw error
        } catch (error: Exception) {
            throw AssertionError("Android auth wire validation failed (${error.javaClass.simpleName}); inspect isolated service diagnostics")
        } finally {
            bearer = null
            client.dispatcher.executorService.shutdown()
            client.connectionPool.evictAll()
        }
    }

    private fun <T : Any> data(response: Response<ApiResponse<T>>): T {
        if (!response.isSuccessful) {
            response.errorBody()?.close()
            throw AssertionError("Auth endpoint HTTP ${response.code()}")
        }
        return response.body()?.data ?: throw AssertionError("Auth endpoint returned no data")
    }
}
