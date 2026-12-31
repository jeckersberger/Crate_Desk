package com.rentflow.scanner.data.preferences

import com.google.gson.JsonParser
import java.util.Base64

data class QueueOwner(val tenantId: String, val userId: String)

data class AuthSnapshot(val accessToken: String?, val refreshToken: String?, val tenantId: String?, val owner: QueueOwner?)

internal fun queueOwner(accessToken: String?, storedTenant: String?): QueueOwner? = runCatching {
    if (accessToken.isNullOrBlank()) return null
    val parts = accessToken.split('.')
    if (parts.size != 3) return null
    val claims = JsonParser.parseString(String(Base64.getUrlDecoder().decode(parts[1]), Charsets.UTF_8)).asJsonObject
    val user = claims.get("sub")?.asString?.takeIf { it.isNotBlank() } ?: return null
    val tenant = claims.get("tenant_id")?.asString?.takeIf { it.isNotBlank() } ?: return null
    if (!storedTenant.isNullOrBlank() && storedTenant != tenant) return null
    QueueOwner(tenant, user)
}.getOrNull()
