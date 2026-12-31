package com.rentflow.scanner.data.api

import retrofit2.Response
import retrofit2.http.GET
import retrofit2.http.Path
import retrofit2.http.Query

interface DeviceChecksApi {
    /** Newest check first. */
    @GET("api/v1/maintenance/echeck/{id}")
    suspend fun electricalChecks(@Path("id") equipmentId: String): Response<ApiResponse<List<ElectricalCheckDto>>>

    /** Earliest due date first. */
    @GET("api/v1/maintenance-schedules")
    suspend fun schedules(@Query("equipment_id") equipmentId: String, @Query("is_active") active: Boolean = true,
        @Query("per_page") perPage: Int = 100): Response<ApiResponse<List<MaintenanceScheduleDto>>>
}

data class ElectricalCheckDto(val check_date: String? = null, val next_check_date: String? = null, val result: String? = null)
data class MaintenanceScheduleDto(val name: String? = null, val next_due_at: String? = null, val is_active: Boolean? = null)
