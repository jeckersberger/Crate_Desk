package com.rentflow.scanner.data.service

import okhttp3.Interceptor
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import java.io.IOException

class UpdateVerificationTest {
    @get:Rule val folder = TemporaryFolder()
    private val server = "https://dash.example"
    private val hash = "ab".repeat(32)
    private val requests = mutableListOf<Request>()
    private fun release(version: String = "\"2.4.0\"", code: String = "20400", file: String = "\"cratedesk-scanner-2.4.0.apk\"", size: String = "3", sha: String = "\"$hash\"") =
        """{"version":$version,"version_code":$code,"file":$file,"size":$size,"sha256":$sha}"""
    private fun source(code: Int = 200, body: String = "", headers: Map<String, String> = emptyMap()) =
        UpdateSource(UpdateSource.defaultClient().newBuilder().addInterceptor(Interceptor { chain ->
            requests += chain.request()
            Response.Builder().request(chain.request()).protocol(Protocol.HTTP_1_1).code(code).message("x")
                .apply { headers.forEach { (k, v) -> header(k, v) } }.body(body.toResponseBody()).build()
        }).build())
    private fun check(body: String, server: String = this.server) = source(body = body).latest(server, 20315)
    private val info = UpdateInfo("2.4.0", "https://dash.example/scanner-app/cratedesk-scanner-2.4.0.apk", 3, hash, server)

    @Test fun newerVersionComesFromTheConfiguredServerWithoutToken() {
        assertEquals(UpdateCheck.Available(info), check(release()))
        assertEquals(UpdateCheck.Available(info), check(release(sha = "\"${hash.uppercase()}\"")))
        assertEquals("https://dash.example/scanner-app/latest.json", requests.first().url.toString())
        assertNull(requests.first().header("Authorization"))
        val local = check(release(), "http://192.168.1.5:8080") as UpdateCheck.Available
        assertEquals("http://192.168.1.5:8080/scanner-app/cratedesk-scanner-2.4.0.apk", local.info.downloadUrl)
    }

    @Test fun currentVersionAndFailedCheckAreDifferentAnswers() {
        assertEquals(UpdateCheck.Current, check(release(code = "20315"))); assertEquals(UpdateCheck.Current, check(release(code = "1")))
        listOf("", "[]", "null", "{}", "<!doctype html><html></html>", "x".repeat(20_000)).forEach { assertTrue(it.take(20), check(it) is UpdateCheck.Failed) }
        listOf(404, 500, 401, 301, 302).forEach { assertTrue(source(it, release(), mapOf("Location" to "https://evil.example/")).latest(server, 1) is UpdateCheck.Failed) }
        val offline = UpdateSource(OkHttpClient.Builder().addInterceptor(Interceptor { throw IOException("offline") }).build())
        assertTrue((offline.latest(server, 1) as UpdateCheck.Failed).reason.contains("keine Verbindung"))
    }

    @Test fun checksumSizeAndFileNameAreMandatory() {
        listOf(release(sha = "null"), release(sha = "\"\""), release(sha = "\"${"g".repeat(64)}\""), release(size = "0"), release(size = "-1"), release(size = "1.5"),
            release(size = "9999999999"), release(size = "\"3\""), release(code = "0"), release(code = "\"20400\""), release(version = "\"neu\""), release(version = "2.4"),
            release().replace("sha256", "sha1")).forEach { assertTrue(it, check(it) is UpdateCheck.Failed) }
        listOf("../app.apk", "a/b.apk", "https://evil.example/a.apk", "//evil.example/a.apk", "..\\\\a.apk", ".apk", "a.zip", "a.apk?x", "%2e%2e.apk", "")
            .forEach { assertTrue(it, check(release(file = "\"$it\"")) is UpdateCheck.Failed) }
    }

    @Test fun missingOrUnencryptedServerIsNotAsked() {
        listOf("", "http://dash.example", "unsinn").forEach { assertTrue(it, check(release(), it) is UpdateCheck.Failed) }
        assertTrue(requests.isEmpty())
        assertThrows(IllegalArgumentException::class.java) { source(body = "abc").download(info.copy(downloadUrl = "http://dash.example/scanner-app/a.apk"), File(folder.root, "x")) }
        assertTrue(requests.isEmpty())
    }

    @Test fun redirectsAreNeverFollowed() {
        val client = UpdateSource.defaultClient()
        assertFalse(client.followRedirects); assertFalse(client.followSslRedirects)
    }

    @Test fun onlyACompleteDownloadLeavesAFile() {
        val file = File(folder.root, "update.apk")
        source(body = "abc").download(info, file); assertEquals("abc", file.readText())
        listOf(source(body = "ab"), source(body = "abcd"), source(404, "abc"), source(302, "abc", mapOf("Location" to "https://evil.example/"))).forEach {
            file.writeText("old")
            assertThrows(IllegalArgumentException::class.java) { it.download(info, file) }
            assertFalse(file.exists())
        }
    }

    private val installed = PackageFacts("com.rentflow.scanner", 20315, setOf("own"))
    private val good = PackageFacts("com.rentflow.scanner", 20400, setOf("own"))
    private fun refused(candidate: PackageFacts?, expected: String = hash) =
        runCatching { requireTrustedUpdate(installed, candidate, expected, hash) }.exceptionOrNull() is IllegalArgumentException

    @Test fun onlyNewerFileSignedWithTheSameKeyIsInstalled() {
        requireTrustedUpdate(installed, good, hash.uppercase(), hash); assertTrue(refused(good, ""))
        assertTrue(refused(good, "cd".repeat(32))); assertTrue(refused(null))
        assertTrue(refused(good.copy(signers = setOf("other")))); assertTrue(refused(good.copy(signers = setOf("own", "other"))))
        assertTrue(refused(good.copy(signers = emptySet()))); assertTrue(refused(good.copy(name = "com.other")))
        assertTrue(refused(good.copy(versionCode = 20315))); assertTrue(refused(good.copy(versionCode = 1)))
    }
}
