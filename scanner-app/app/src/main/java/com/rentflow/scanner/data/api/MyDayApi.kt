package com.rentflow.scanner.data.api

import retrofit2.Response
import retrofit2.http.*

/** What the signed-in person has to do: own assignments, tours and tasks. */
interface MyDayApi {
    @GET("api/v1/crew/me/assignments")
    suspend fun assignments(): Response<ApiResponse<List<AssignmentDto>>>

    @POST("api/v1/crew/me/assignments/{id}/response")
    suspend fun answer(@Path("id") id: String, @Body body: AssignmentAnswer): Response<ApiResponse<AssignmentDto>>

    @GET("api/v1/transport-orders?driver=me&status=open&sort=asc&per_page=50")
    suspend fun tours(): Response<ApiResponse<List<TourDto>>>

    @GET("api/v1/transport-orders/{id}")
    suspend fun tour(@Path("id") id: String): Response<ApiResponse<TourDto>>

    @GET("api/v1/transport-orders/{id}/items")
    suspend fun load(@Path("id") id: String): Response<ApiResponse<List<TourItemDto>>>

    @PATCH("api/v1/transport-orders/{id}/status")
    suspend fun setTourStatus(@Path("id") id: String, @Body body: TourStep): Response<ApiResponse<TourDto>>

    /** Also reports a tour on the road as delivered. */
    @POST("api/v1/transport-orders/{id}/delivery-proof")
    suspend fun recordDelivery(@Path("id") id: String, @Body body: DeliveryBody): Response<ApiResponse<TourDto>>

    @GET("api/v1/tasks?view=mine&per_page=100")
    suspend fun tasks(): Response<ApiResponse<List<TaskDto>>>

    @PATCH("api/v1/tasks/{id}/status")
    suspend fun setTaskStatus(@Path("id") id: String, @Body body: TaskStep): Response<ApiResponse<TaskDto>>
}

data class AssignmentDto(val id: String? = null, val project_id: String? = null, val role: String? = null, val start_date: String? = null,
    val end_date: String? = null, val starts_at: String? = null, val ends_at: String? = null, val place: String? = null,
    val status: String? = null, val notes: String? = null)
data class AssignmentAnswer(val status: String, val message: String)

data class TourDto(val id: String? = null, val type: String? = null, val status: String? = null, val pickup_address: String? = null,
    val delivery_address: String? = null, val scheduled_at: String? = null, val arrival_at: String? = null, val km_start: Int? = null,
    val km_end: Int? = null, val notes: String? = null, val item_count: Int? = null, val has_delivery_proof: Boolean? = null)
data class TourItemDto(val id: String? = null, val equipment_name: String? = null, val quantity: Int? = null, val notes: String? = null)
data class TourStep(val status: String, val km_start: Int? = null, val km_end: Int? = null)
data class DeliveryBody(val recipient_name: String, val delivered_at: String, val notes: String, val signature: String, val km_start: Int? = null)

data class TaskDto(val id: String? = null, val title: String? = null, val description: String? = null, val status: String? = null,
    val priority: String? = null, val due_date: String? = null, val due_time: String? = null, val overdue: Boolean? = null,
    val project_name: String? = null, val customer_name: String? = null, val equipment_name: String? = null, val revision: Long? = null)
data class TaskStep(val status: String, val expected_revision: Long)
