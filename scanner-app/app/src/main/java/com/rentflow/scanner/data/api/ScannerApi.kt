package com.rentflow.scanner.data.api

import com.rentflow.scanner.data.preferences.QueueOwner
import retrofit2.Response
import retrofit2.http.*

interface ScannerApi {
    @GET("api/v1/equipment/{id}")
    suspend fun equipment(@Path("id") id: String, @Tag owner: QueueOwner): Response<ApiResponse<EquipmentDto>>
    @GET("api/v1/scanner/resolve/{identifier}")
    suspend fun resolveBarcode(@Path("identifier") identifier: String, @Tag owner: QueueOwner? = null, @Query("kind") kind: String? = null,
        @Query("project_id") projectId: String? = null): Response<ApiResponse<ResolvedEquipment>>

    @POST("api/v1/scanner/bulk")
    suspend fun syncOffline(@Body request: BulkSyncRequest, @Tag owner: QueueOwner? = null, @Tag server: RfidServer? = null): Response<ApiResponse<BulkSyncResponse>>

    @POST("api/v1/scanner/sessions")
    suspend fun createSession(@Body request: SessionCreateRequest, @Tag owner: QueueOwner? = null, @Tag server: RfidServer? = null): Response<ApiResponse<SessionDto>>

    @PUT("api/v1/scanner/sessions/{id}/end")
    suspend fun endSession(@Path("id") id: String, @Tag owner: QueueOwner? = null, @Tag server: RfidServer? = null): Response<ApiResponse<SessionDto>>

    @POST("api/v1/scanner/devices/register")
    suspend fun registerDevice(@Body request: DeviceRegistration): Response<ApiResponse<Unit>>

    @GET("api/v1/scanner/devices/ring")
    suspend fun checkRingCommand(@Query("device_id") deviceId: String): Response<ApiResponse<RingCommandResponse>>

    @POST("api/v1/scanner/devices/ring-ack")
    suspend fun acknowledgeRing(@Body body: Map<String, String>): Response<ApiResponse<Unit>>

    @POST("api/v1/scanner/sessions/{id}/signature")
    suspend fun uploadSignature(@Path("id") sessionId: String, @Body body: Map<String, String>, @Tag owner: QueueOwner? = null, @Tag server: RfidServer? = null): Response<ApiResponse<Unit>>

    @GET("api/v1/scanner/events")
    suspend fun scanHistory(@Query("equipment_id") equipmentId: String): Response<ApiResponse<List<ScanEventDto>>>

    @POST("api/v1/projects")
    suspend fun createProject(@Body request: CreateProjectRequest): Response<ApiResponse<ProjectCreated>>

    @GET("api/v1/customers/search")
    suspend fun searchCustomers(@Query("q") query: String): Response<ApiResponse<List<CustomerDto>>>

    @POST("api/v1/customers")
    suspend fun createCustomer(@Body request: CreateCustomerRequest): Response<ApiResponse<CustomerDto>>

}

/** Field names and types as decoded by the project service; dates are YYYY-MM-DD. */
data class CreateProjectRequest(
    val name: String,
    val customer_id: String? = null,
    val contact_name: String? = null,
    val contact_email: String? = null,
    val contact_phone: String? = null,
    val venue_address: String? = null,
    val start_date: String? = null,
    val end_date: String? = null,
    val notes: String? = null,
)

data class ProjectCreated(
    val id: String,
    val name: String,
    val status: String? = null,
    val contact_name: String? = null,
)

data class CustomerDto(
    val id: String,
    val company_name: String,
    val customer_number: String? = null,
    val email: String? = null,
    val phone: String? = null,
    val billing_address_street: String? = null,
    val billing_address_city: String? = null,
    val billing_address_zip: String? = null,
    val billing_address_country: String? = null,
)

data class CreateCustomerRequest(
    val company_name: String,
    val email: String? = null,
    val phone: String? = null,
    val billing_address_street: String? = null,
    val billing_address_city: String? = null,
    val billing_address_zip: String? = null,
    val billing_address_country: String? = null,
)
