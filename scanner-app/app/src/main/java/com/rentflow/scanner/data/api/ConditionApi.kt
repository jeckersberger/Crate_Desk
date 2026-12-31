package com.rentflow.scanner.data.api

import retrofit2.Response
import retrofit2.http.*

/** Meter readings and returned material that waits to be cleaned. */
interface ConditionApi {
    @GET("api/v1/rental/projects/{id}/readings")
    suspend fun projectReadings(@Path("id") projectId: String): Response<ApiResponse<List<ReadingDeviceDto>>>

    /** Newest reading first. */
    @GET("api/v1/equipment/{id}/readings")
    suspend fun deviceReadings(@Path("id") equipmentId: String): Response<ApiResponse<DeviceReadingsDto>>

    @POST("api/v1/equipment/{id}/readings")
    suspend fun addReading(@Path("id") equipmentId: String, @Body reading: NewReading): Response<ApiResponse<ReadingDto>>

    @GET("api/v1/equipment-cleaning")
    suspend fun cleaning(): Response<ApiResponse<List<CleaningDto>>>

    /** The total, not the difference: repeating the request changes nothing. */
    @PUT("api/v1/equipment-cleaning/{id}")
    suspend fun setCleaned(@Path("id") id: String, @Body body: CleanedBody): Response<ApiResponse<CleaningDto>>
}

data class ReadingDeviceDto(val equipment_id: String? = null, val name: String? = null, val kinds: List<String>? = null,
    val checked_out: Boolean? = null, val returned: Boolean? = null, val last: Map<String, Double>? = null, val readings: List<ReadingDto>? = null)
data class DeviceReadingsDto(val kinds: List<String>? = null, val readings: List<ReadingDto>? = null)
data class ReadingDto(val id: String? = null, val kind: String? = null, val value: Double? = null, val moment: String? = null)
data class NewReading(val id: String, val kind: String, val value: Double, val moment: String, val project_id: String?, val note: String, val lower: Boolean)

data class CleaningDto(val id: String? = null, val equipment_id: String? = null, val equipment_name: String? = null, val barcode: String? = null,
    val unit: String? = null, val quantity: Int? = null, val cleaned: Int? = null, val returned_at: String? = null)
data class CleanedBody(val cleaned: Int)
