package com.rentflow.scanner.data.api

import com.rentflow.scanner.domain.model.Project
import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.GET
import retrofit2.http.POST
import retrofit2.http.Path
import retrofit2.http.Query

interface ProjectApi {
    @GET("api/v1/projects")
    suspend fun listProjects(
        @Query("search") search: String? = null,
        @Query("status") status: String? = null,
        @Query("page") page: Int = 1,
        @Query("per_page") perPage: Int = 100,
    ): Response<ApiResponse<List<Project>>>

    @GET("api/v1/projects/{id}/equipment")
    suspend fun listProjectEquipment(@Path("id") projectId: String): Response<ApiResponse<List<ProjectAllocationDto>>>

    @GET("api/v1/rental/equipment/{id}/allocations")
    suspend fun listEquipmentAllocations(@Path("id") equipmentId: String): Response<ApiResponse<List<ProjectAllocationDto>>>

    @GET("api/v1/projects/{id}")
    suspend fun getProject(@Path("id") projectId: String): Response<ApiResponse<Project>>

    @GET("api/v1/equipment/{id}")
    suspend fun getEquipment(@Path("id") equipmentId: String): Response<ApiResponse<EquipmentDto>>

    /** Role "user" may only add; the server sets the quantity instead of adding to it. */
    @POST("api/v1/projects/{id}/equipment")
    suspend fun addEquipment(@Path("id") projectId: String, @Body request: AddEquipmentRequest): Response<ApiResponse<ProjectAllocationDto>>
}

data class AddEquipmentRequest(
    val operation_id: String,
    val equipment_id: String,
    val quantity: Int,
    val allocated_from: String? = null,
    val allocated_until: String? = null,
    val notes: String? = null,
)
