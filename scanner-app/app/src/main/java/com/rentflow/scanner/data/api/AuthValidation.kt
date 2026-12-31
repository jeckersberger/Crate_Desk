package com.rentflow.scanner.data.api

import com.google.gson.JsonElement
import com.google.gson.JsonParser
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.data.preferences.queueOwner
import com.rentflow.scanner.domain.model.User
import com.rentflow.scanner.i18n.text
import java.time.Instant
import java.util.Base64
import java.util.UUID

internal data class ValidatedTokens(val access: String, val refresh: String, val owner: QueueOwner)

/** Validates response consistency; the server remains responsible for JWT signatures. */
internal fun AuthTokens.validate(expected: QueueOwner): ValidatedTokens {
    val access = access_token?.takeIf { it.isNotBlank() } ?: error(text(R.string.sign_in_token_missing))
    val refresh = refresh_token?.takeIf { it.isNotBlank() } ?: error(text(R.string.refresh_token_missing))
    require(queueOwner(access, expected.tenantId) == expected) { text(R.string.token_user_do_not_belong_same) }
    val claims = JsonParser.parseString(String(Base64.getUrlDecoder().decode(access.split('.')[1]), Charsets.UTF_8)).asJsonObject
    val expires = claims.get("exp")?.asLong ?: error(text(R.string.token_expiry_missing))
    require(expires > Instant.now().epochSecond) { text(R.string.sign_in_token_has_expired) }
    return ValidatedTokens(access, refresh, expected)
}

internal fun LoginUser.toDomainUser(): User {
    val userId = UUID.fromString(id).toString()
    val tenantId = UUID.fromString(tenant_id).toString()
    require(userId != "00000000-0000-0000-0000-000000000000" && tenantId != "00000000-0000-0000-0000-000000000000") { text(R.string.user_or_company_missing) }
    val address = email?.takeIf { it.isNotBlank() } ?: error(text(R.string.user_address_missing))
    val normalizedRoles = role?.trim()?.takeIf { it.isNotEmpty() }?.let { listOf(it.lowercase()) }
        ?: roles.orEmpty().map { it.trim().lowercase() }.filter { it.isNotEmpty() }.distinct()
    require(normalizedRoles.isNotEmpty()) { text(R.string.user_role_missing) }
    return User(id = userId, email = address, first_name = first_name, last_name = last_name,
        roles = normalizedRoles, tenantId = tenantId, tenant_id = tenantId)
}

class AuthFailure(val httpStatus: Int, val code: String?, message: String, val details: JsonElement? = null) : Exception(message)

internal fun authFailure(status: Int, raw: String?, fallback: String): AuthFailure {
    return try {
        val root = JsonParser.parseString(raw).asJsonObject
        val error = root.get("error")
        val obj = error?.takeIf { it.isJsonObject }?.asJsonObject
        val message = obj?.get("message")?.asString
            ?: root.get("message")?.takeUnless { it.isJsonNull }?.asString
            ?: error?.takeIf { it.isJsonPrimitive && it.asJsonPrimitive.isString }?.asString
            ?: fallback
        AuthFailure(status, obj?.get("code")?.asString ?: root.get("code")?.takeUnless { it.isJsonNull }?.asString, message, obj)
    } catch (_: Exception) {
        AuthFailure(status, null, fallback)
    }
}
