package com.rentflow.scanner.data.api

import android.content.Context
import com.rentflow.scanner.data.db.PendingScanDao
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.ui.navigation.Routes
import io.mockk.*
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.util.UUID

class EquipmentIdentityTest {
    @Test fun detailUsesUuidAndNeverResolvesSharedOrBlankBarcode() = runTest {
        val api = mockk<ScannerApi>(); val tokens = mockk<TokenManager>()
        val owner = QueueOwner(UUID.randomUUID().toString(), UUID.randomUUID().toString())
        every { tokens.currentOwner() } returns owner
        val repo = ScannerRepository(api, mockk<PendingScanDao>(), mockk<BookingQueue>(), tokens, mockk<Context>(), mockk<BookingRecovery>(relaxed = true))
        val id = UUID.randomUUID().toString()
        coEvery { api.equipment(id, owner) } returns Response.success(ApiResponse(EquipmentDto(id, "SHARED/?#"), null))
        assertEquals("equipment/$id", Routes.equipmentDetail(id))
        assertEquals(id, repo.equipmentById(id).getOrThrow().id)
        coVerify(exactly = 0) { api.resolveBarcode(any(), any(), any()) }
        coEvery { api.equipment(id, owner) } returns Response.success(ApiResponse(EquipmentDto(UUID.randomUUID().toString(), "SHARED/?#"), null))
        assertTrue(repo.equipmentById(id).isFailure)
    }
}
