package com.rentflow.scanner.data.api

import com.google.gson.JsonObject
import com.rentflow.scanner.data.preferences.QueueOwner
import retrofit2.Response
import retrofit2.http.*

data class FinalizeBookingRequest(val session_type: String, val project_id: String,
    val event_ids: List<String>, val signature_data: String? = null)

interface BookingProtocolApi {
    @PUT("api/v1/scanner/sessions/{id}/finalize")
    suspend fun finalize(@Path("id") id: String, @Body request: FinalizeBookingRequest,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<JsonObject>>
}
