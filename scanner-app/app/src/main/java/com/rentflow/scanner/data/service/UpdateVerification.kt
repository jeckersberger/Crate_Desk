package com.rentflow.scanner.data.service

import com.google.gson.JsonObject
import com.google.gson.JsonParser
import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text
import okhttp3.HttpUrl

/** Outcome of asking the server; "no newer version" and "could not check" are different answers. */
sealed interface UpdateCheck {
    data object Current : UpdateCheck
    data class Available(val info: UpdateInfo) : UpdateCheck
    data class Failed(val reason: String) : UpdateCheck
}

/** Identity of an app package as far as it matters for an update. */
data class PackageFacts(val name: String, val versionCode: Long, val signers: Set<String>)

/**
 * Reads latest.json of the CrateDesk server. The file must lie next to it, so only a plain file name is
 * accepted and [address] turns it into the download address.
 */
internal fun parseRelease(body: String, installedCode: Long, server: String, address: (String) -> HttpUrl): UpdateCheck = try {
    val release = JsonParser.parseString(body).asJsonObject
    val version = release.text("version")
    val code = release.number("version_code")
    val file = release.text("file")
    val size = release.number("size")
    val sha256 = release.text("sha256").lowercase()
    require(Regex("""\d{1,9}(\.\d{1,9}){0,3}""").matches(version) && code > 0) { text(R.string.version_sent_by_server_cannot_read) }
    require(Regex("""[A-Za-z0-9][A-Za-z0-9._-]{0,127}\.apk""").matches(file)) { text(R.string.unexpected_file_name_update_not_downloaded) }
    require(size in 1..MAX_APK_BYTES) { text(R.string.size_sent_by_server_invalid) }
    require(Regex("[0-9a-f]{64}").matches(sha256)) { text(R.string.checksum_from_server_missing_or_cannot) }
    if (code <= installedCode) UpdateCheck.Current
    else UpdateCheck.Available(UpdateInfo(version, address(file).toString(), size, sha256, server))
} catch (e: IllegalArgumentException) { UpdateCheck.Failed(e.message ?: INVALID_ANSWER) }
catch (_: RuntimeException) { UpdateCheck.Failed(INVALID_ANSWER) }

private val INVALID_ANSWER: String get() = text(R.string.invalid_update_response)
private const val MAX_APK_BYTES = 300L * 1024 * 1024

private fun JsonObject.text(key: String): String {
    val value = get(key)?.takeIf { it.isJsonPrimitive && it.asJsonPrimitive.isString }
    return requireNotNull(value) { text(R.string.update_response_incomplete, key) }.asString
}

private fun JsonObject.number(key: String): Long {
    val value = get(key)?.takeIf { it.isJsonPrimitive && it.asJsonPrimitive.isNumber }
    return requireNotNull(value) { text(R.string.update_response_incomplete, key) }.asBigDecimal.longValueExact()
}

/**
 * Checks the downloaded file before the installer opens. The checksum only covers damage in transit,
 * because it comes from the same server as the file. The proof of origin is the signing certificate.
 */
internal fun requireTrustedUpdate(installed: PackageFacts, candidate: PackageFacts?, expectedSha256: String, actualSha256: String) {
    require(expectedSha256.equals(actualSha256, ignoreCase = true)) { text(R.string.checksum_wrong_file_not_installed) }
    requireNotNull(candidate) { text(R.string.downloaded_file_not_readable_android_app) }
    require(candidate.name == installed.name) { text(R.string.downloaded_file_belongs_another_app) }
    require(candidate.signers.isNotEmpty() && candidate.signers == installed.signers) { text(R.string.file_not_signed_with_key_app) }
    require(candidate.versionCode > installed.versionCode) { text(R.string.downloaded_version_not_newer_than_installed) }
}
