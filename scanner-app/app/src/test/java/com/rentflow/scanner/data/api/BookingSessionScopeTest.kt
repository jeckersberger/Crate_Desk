package com.rentflow.scanner.data.api

import android.content.Context
import com.rentflow.scanner.data.db.PendingScanDao
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.data.repository.*
import io.mockk.*
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response

class BookingSessionScopeTest {
    private val api = mockk<ScannerApi>()
    private val scope = RfidOwner("https://original.invalid", QueueOwner("tenant", "user"))
    private val recovery = mockk<BookingRecovery>(relaxed = true).also {
        coEvery { it.requestOwner(any(), any()) } returns scope
    }
    private val repo = ScannerRepository(api, mockk<PendingScanDao>(), mockk<BookingQueue>(),
        mockk<TokenManager>(), mockk<Context>(), recovery)
    private val active = SessionDto("session", "checkout", "2026-09-28T12:00:00Z", "project", "tenant", "user", "active")

    @Test fun createUsesCapturedScopeAndRejectsWrongProjectTenantOrType() = runTest {
        coEvery { api.createSession(any(), scope.account, RfidServer(scope.server)) } returns Response.success(ApiResponse(active, null))
        assertEquals("session", repo.createSession("checkout", "project").getOrThrow().id)
        for (wrong in listOf(active.copy(project_id = "other"), active.copy(tenant_id = "other"), active.copy(session_type = "checkin"))) {
            coEvery { api.createSession(any(), scope.account, RfidServer(scope.server)) } returns Response.success(ApiResponse(wrong, null))
            assertTrue(repo.createSession("checkout", "project").isFailure)
        }
    }
    @Test fun endAndSignatureKeepScopeAndRejectLateAccountChange() = runTest {
        coEvery { api.endSession("session", scope.account, RfidServer(scope.server)) } returns Response.success(ApiResponse(active.copy(status = "completed"), null))
        assertTrue(repo.endSession("session").isSuccess)
        coEvery { api.endSession("session", scope.account, RfidServer(scope.server)) } returns Response.success(ApiResponse(active.copy(id = "other", status = "completed"), null))
        assertTrue(repo.endSession("session").isFailure)
        coEvery { api.uploadSignature("session", mapOf("signature_data" to "frozen"), scope.account, RfidServer(scope.server)) } coAnswers {
            coEvery { recovery.requestOwner(any(), any()) } returns scope.copy(account = QueueOwner("tenant", "different"))
            Response.success(ApiResponse(Unit, null))
        }
        assertTrue(repo.uploadSignature("session", "frozen").isFailure)
    }
}
