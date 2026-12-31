package com.rentflow.scanner.data.service

import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.ServerAddress
import com.rentflow.scanner.i18n.text
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import java.io.File
import java.io.IOException
import java.util.concurrent.TimeUnit

/**
 * Reads updates from the CrateDesk server set in the app.
 * It has its own client: no redirects, and the access token is not sent for a public file.
 */
internal class UpdateSource(private val client: OkHttpClient = defaultClient()) {

    fun latest(server: String, installedCode: Long): UpdateCheck {
        if (server.isBlank()) return UpdateCheck.Failed(text(R.string.enter_server_address_first))
        val origin = server.toHttpUrlOrNull()?.takeIf(ServerAddress::isAllowed) ?: return UpdateCheck.Failed(ServerAddress.INSECURE)
        return try {
            get(folder(origin, "latest.json")).use { response ->
                when (response.code) {
                    200 -> {
                        val body = response.peekBody(MAX_INFO_BYTES + 1)
                        if (body.contentLength() > MAX_INFO_BYTES) UpdateCheck.Failed(text(R.string.invalid_update_response))
                        else parseRelease(body.string(), installedCode, server) { folder(origin, it) }
                    }
                    404 -> UpdateCheck.Failed(text(R.string.no_app_version_published_on_server))
                    else -> UpdateCheck.Failed(text(R.string.update_check_failed_http, response.code))
                }
            }
        } catch (_: IOException) {
            UpdateCheck.Failed(text(R.string.update_check_failed_no_connection))
        }
    }

    /** Writes exactly the announced number of bytes to [target] or fails without leaving a file behind. */
    fun download(info: UpdateInfo, target: File) {
        try {
            val url = requireNotNull(info.downloadUrl.toHttpUrlOrNull()?.takeIf(ServerAddress::isAllowed)) { ServerAddress.INSECURE }
            get(url).use { response ->
                require(response.code == 200) { text(R.string.download_failed_http, response.code) }
                val input = requireNotNull(response.body).byteStream()
                target.outputStream().use { output ->
                    val buffer = ByteArray(64 * 1024)
                    var total = 0L
                    while (true) {
                        val count = input.read(buffer)
                        if (count < 0) break
                        total += count
                        require(total <= info.size) { WRONG_SIZE }
                        output.write(buffer, 0, count)
                    }
                    require(total == info.size) { WRONG_SIZE }
                }
            }
        } catch (e: IOException) {
            target.delete()
            throw IllegalArgumentException(text(R.string.download_failed_check_connection_try_again), e)
        } catch (e: IllegalArgumentException) {
            target.delete()
            throw e
        }
    }

    private fun get(url: HttpUrl) = client.newCall(Request.Builder().url(url).header("Cache-Control", "no-cache").build()).execute()

    private fun folder(origin: HttpUrl, file: String): HttpUrl =
        origin.newBuilder().encodedPath("/").query(null).fragment(null).addPathSegment("scanner-app").addPathSegment(file).build()

    companion object {
        private const val MAX_INFO_BYTES = 16L * 1024
        private val WRONG_SIZE: String get() = text(R.string.downloaded_file_does_not_have_announced)

        fun defaultClient(): OkHttpClient = OkHttpClient.Builder()
            .followRedirects(false)
            .followSslRedirects(false)
            .connectTimeout(10, TimeUnit.SECONDS)
            .readTimeout(30, TimeUnit.SECONDS)
            .build()
    }
}
