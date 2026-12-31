package com.rentflow.scanner.data.api

import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/**
 * Single rule for every server address the app stores or contacts.
 *
 * HTTPS is mandatory because each request carries the access token. Plain HTTP is only accepted for
 * hosts that cannot be reached over the public internet: warehouses often run the server in their own
 * network, where a publicly trusted certificate cannot be issued. Android's network security config
 * cannot express address ranges, so the exception is enforced here instead of in the manifest.
 */
object ServerAddress {
    val INSECURE: String get() = text(R.string.unencrypted_connections_http_only_allowed_in)
    private val INVALID: String get() = text(R.string.server_address_invalid_example_https_dash)

    /** Returns the bare origin without trailing slash, or fails with a message for the user. */
    fun normalize(input: String): String {
        val text = input.trim()
        require(text.isNotEmpty()) { text(R.string.server_address_missing) }
        val candidate = if ("://" in text) text else "https://$text"
        val url = candidate.toHttpUrlOrNull()
        require(url != null && url.encodedPath == "/" && url.query == null && url.fragment == null &&
            url.username.isEmpty() && url.password.isEmpty()) { INVALID }
        require(isAllowed(url)) { INSECURE }
        return url.toString().trimEnd('/')
    }

    /** Keeps the stored spelling for an unchanged server, because saved drafts are bound to that text. */
    fun update(stored: String, input: String): String {
        val next = normalize(input)
        val same = stored.trim().toHttpUrlOrNull()?.let { sameOrigin(it, next.toHttpUrlOrNull()!!) } ?: false
        return if (same) stored.trim().trimEnd('/') else next
    }

    fun isAllowed(url: HttpUrl): Boolean = url.isHttps || isLocalHost(url.host)

    private fun sameOrigin(a: HttpUrl, b: HttpUrl) = a.scheme == b.scheme && a.host == b.host && a.port == b.port

    /** Private/loopback address literals and names that public DNS never resolves. */
    internal fun isLocalHost(host: String): Boolean {
        val name = host.lowercase().removeSuffix(".")
        if (':' in name) return isLocalIpv6(name)
        val parts = name.split('.')
        if (parts.size == 4 && parts.all { it.toIntOrNull() in 0..255 }) {
            val (a, b) = parts.map(String::toInt)
            return a == 10 || a == 127 || a == 192 && b == 168 || a == 172 && b in 16..31 || a == 169 && b == 254
        }
        // A bare number would be read as an address (for example 134744072 is 8.8.8.8), not as a name.
        if (parts.size == 1) return name.first().isLetter()
        return LOCAL_SUFFIXES.any(name::endsWith)
    }

    private fun isLocalIpv6(host: String): Boolean {
        if (host == "::1") return true
        val first = host.substringBefore(':').toIntOrNull(16) ?: return false
        return first and 0xfe00 == 0xfc00 || first and 0xffc0 == 0xfe80
    }

    private val LOCAL_SUFFIXES = listOf(".local", ".lan", ".internal", ".home.arpa", ".localhost")
}
