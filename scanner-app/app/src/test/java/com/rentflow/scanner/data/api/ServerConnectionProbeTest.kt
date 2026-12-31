package com.rentflow.scanner.data.api

import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Test

class ServerConnectionProbeTest {
    private val valid = """{"data":{"is_completed":true,"has_setup_state":true,"has_setup_token":false}}"""

    private fun probe(code: Int, body: String, contentType: String = "application/json") = ServerConnectionProbe(
        OkHttpClient.Builder().addInterceptor { chain ->
            assertEquals("/api/v1/setup/status", chain.request().url.encodedPath)
            assertEquals("GET", chain.request().method)
            assertNull(chain.request().header("Authorization"))
            assertNull(chain.request().header("X-Tenant-ID"))
            Response.Builder().request(chain.request()).protocol(Protocol.HTTP_1_1)
                .code(code).message("Fixture").body(body.toResponseBody(contentType.toMediaType())).build()
        }.build()
    )

    @Test fun acceptsActualPublicSetupContractRegardlessOfSetupCompletion() {
        assertTrue(probe(200, valid).check("http://192.168.0.10:8080/"))
        assertTrue(probe(200, valid.replace("true", "false")).check("https://server.invalid"))
    }

    @Test fun rejectsWrongGatewayErrorsRedirectsAndUnrelatedSuccessfulResponses() {
        listOf(301, 401, 403, 404, 500).forEach { code ->
            assertFalse("Rejected status $code", probe(code, valid).check("https://server.invalid"))
        }
        listOf("{}", "[]", "null", """{"data":{"id":"user"}}""",
            """{"data":{"is_completed":"true","has_setup_state":true,"has_setup_token":false}}""",
            """{"data":{"is_completed":false,"has_setup_token":false}}""",
            "<html>Frontend</html>").forEach { body ->
            assertFalse(probe(200, body).check("https://server.invalid"))
        }
        assertFalse(probe(200, valid, "text/html").check("https://server.invalid"))
    }

    @Test fun rejectsUnsupportedBaseUrlsBeforeSendingARequest() {
        val client = OkHttpClient.Builder().addInterceptor { error("Invalid URL reached transport") }.build()
        listOf("", "not a URL", "https://server.invalid/api/v1", "https://server.invalid/?token=x",
            "https://user:secret@server.invalid", "https://server.invalid/#fragment").forEach {
            assertFalse(ServerConnectionProbe(client).check(it))
        }
    }
}
