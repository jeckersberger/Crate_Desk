package com.rentflow.scanner.data.repository

import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.domain.model.User
import com.rentflow.scanner.i18n.text
import retrofit2.Response
import javax.inject.Inject
import javax.inject.Singleton

@Singleton
class AuthRepository @Inject constructor(
    private val authApi: AuthApi,
    private val tokenManager: TokenManager,
) {
    suspend fun login(email: String, password: String, tenantSlug: String): Result<Unit> {
        if (tenantSlug.isBlank() || email.isBlank() || password.isBlank()) {
            return Result.failure(IllegalArgumentException(text(R.string.company_id_email_password_required)))
        }
        return authenticate { authApi.login(LoginRequest(email.trim(), password, tenantSlug.trim())) }
    }

    suspend fun qrLogin(qrToken: String): Result<Unit> {
        if (qrToken.isBlank()) return Result.failure(IllegalArgumentException(text(R.string.qr_sign_in_token_missing)))
        return authenticate { authApi.qrLogin(QrLoginRequest(qrToken)) }
    }

    private suspend fun authenticate(request: suspend () -> Response<ApiResponse<LoginResponse>>): Result<Unit> {
        return try {
            val response = request()
            if (!response.isSuccessful) {
                return Result.failure(authFailure(response.code(), response.errorBody()?.use { it.string() }, text(R.string.sign_in_failed)))
            }
            val data = response.body()?.data ?: error(text(R.string.sign_in_response_missing))
            val user = data.user?.toDomainUser() ?: error(text(R.string.user_missing))
            val owner = QueueOwner(requireNotNull(user.tenantId), user.id)
            val tokens = data.tokens?.validate(owner) ?: error(text(R.string.sign_in_tokens_missing))
            tokenManager.saveTokens(tokens.access, tokens.refresh, tokens.owner.tenantId)
            Result.success(Unit)
        } catch (_: Exception) {
            // Malformed response exceptions may contain credentials: do not expose them.
            Result.failure(IllegalStateException(text(R.string.sign_in_failed_invalid_server_response)))
        }
    }

    suspend fun getCurrentUser(): Result<User> {
        return try {
            val response = authApi.me()
            if (!response.isSuccessful) {
                return Result.failure(authFailure(response.code(), response.errorBody()?.use { it.string() }, text(R.string.user_could_not_loaded)))
            }
            val user = response.body()?.data?.toDomainUser() ?: error(text(R.string.user_missing))
            require(tokenManager.currentOwner() == QueueOwner(requireNotNull(user.tenantId), user.id))
            Result.success(user)
        } catch (_: Exception) {
            Result.failure(IllegalStateException(text(R.string.invalid_user_response_or_connection)))
        }
    }

    val ownerFlow get() = tokenManager.ownerFlow
    fun isLoggedIn(): Boolean = tokenManager.currentOwner() != null
    fun logout() { tokenManager.clearTokens() }
}
