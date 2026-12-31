package com.rentflow.scanner.data.api

import android.content.Context
import com.google.gson.Gson
import com.google.gson.reflect.TypeToken
import com.rentflow.scanner.data.db.PendingScanDao
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.data.repository.BookingQueue
import com.rentflow.scanner.data.repository.ScannerRepository
import io.mockk.*
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.util.UUID

class ResolvedEquipmentTest {
    private val gson = Gson()
    private val type = object : TypeToken<ApiResponse<ResolvedEquipment>>() {}.type
    private fun parse(data: String): ApiResponse<ResolvedEquipment> = gson.fromJson("{\"data\":$data}", type)

    @Test fun malformedFoundAndEquipmentNeverBecomeUnknown() = runTest {
        val api = mockk<ScannerApi>()
        val repository = ScannerRepository(api, mockk<PendingScanDao>(), mockk<BookingQueue>(), mockk<TokenManager>(), mockk<Context>(), mockk<com.rentflow.scanner.data.repository.BookingRecovery>(relaxed = true))
        val malformed = listOf("{}", """{"found":"false"}""", """{"found":null}""",
            """{"found":0}""", """{"found":true}""", """{"found":true,"equipment":{}}""",
            """{"found":true,"equipment":{"id":"invalid"}}""")
        for (data in malformed) {
            coEvery { api.resolveBarcode("AB12", kind = "rfid") } answers { Response.success(parse(data)) }
            val error = repository.resolveRfid("AB12").exceptionOrNull()
            assertNotNull(error)
            assertFalse("Malformed reply must not enable unknown-tag assignment", error is IdentifierNotFound)
        }
        coEvery { api.resolveBarcode("AB12", kind = "rfid") } returns Response.success(parse("""{"found":false}"""))
        assertTrue(repository.resolveRfid("AB12").exceptionOrNull() is IdentifierNotFound)
    }
    @Test fun aScannedDeviceBringsTheReasonsWhyItIsBlocked() = runTest {
        val api = mockk<ScannerApi>()
        val repository = ScannerRepository(api, mockk<PendingScanDao>(), mockk<BookingQueue>(), mockk<TokenManager>(), mockk<Context>(), mockk<com.rentflow.scanner.data.repository.BookingRecovery>(relaxed = true))
        coEvery { api.resolveBarcode("C1", kind = "barcode") } returns Response.success(parse(
            """{"found":true,"equipment":{"id":"${UUID.randomUUID()}","name":"Lampe","holds":[{"reason":"Kabel defekt","quantity":1,"active":true}]}}"""))
        assertEquals(listOf("Kabel defekt"), repository.resolveBarcode("C1").getOrThrow().details!!.holds)
    }
    @Test fun validEquipmentRequiresExplicitTrueAndUuid() {
        val id = UUID.randomUUID().toString()
        val resolved = parse("""{"found":true,"equipment":{"id":"$id","rfid_tag":"AB12"}}""").data!!
        assertTrue(resolved.found)
        assertEquals(id, resolved.equipment!!.id)
    }
}
