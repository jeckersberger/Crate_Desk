package com.rentflow.scanner.integration

import androidx.test.platform.app.InstrumentationRegistry
import com.google.gson.Gson
import com.google.gson.JsonObject
import com.rentflow.scanner.data.api.ApiResponse
import com.rentflow.scanner.data.api.ProjectAllocationDto
import com.rentflow.scanner.data.api.ProjectApi
import com.rentflow.scanner.data.api.ScannerApi
import okhttp3.OkHttpClient
import retrofit2.Response
import retrofit2.Retrofit
import retrofit2.converter.gson.GsonConverterFactory
import retrofit2.http.GET
import retrofit2.http.Path
import retrofit2.http.Query
import java.io.Closeable
import java.io.File
import java.time.Instant
import java.util.UUID
import java.util.concurrent.TimeUnit

/** Test-scoped clients never access preferences, Room, Hilt, or the production queue. */
internal class RentalIntegrationFixture : Closeable {
    private val args = InstrumentationRegistry.getArguments()
    private val values: JsonObject = args.getString("rentalConfigFile")?.let { path ->
        require(File(path).isAbsolute) { "Test config path must be absolute" }
        File(path).reader().use { Gson().fromJson(it, JsonObject::class.java) }
    } ?: JsonObject()

    private fun value(key: String, fallback: String? = null): String =
        values.get(key)?.asString ?: args.getString(key) ?: fallback
        ?: throw IllegalArgumentException("Missing rental test argument: $key")

    val projectId = uuid("projectId")
    val equipmentId = uuid("equipmentId")
    val allocationId = uuid("allocationId")
    val packlistId = uuid("packlistId")
    val packingItemId = uuid("packingItemId")
    val rfid = value("rfid").also { require(it.isNotBlank()) }
    val runId = uuid("runId")
    val deviceId = value("deviceId", "android-isolated-rental-test")
    val timestamp = value("timestamp", "2026-09-19T00:00:00Z").also { Instant.parse(it) }
    val quantityTotal = value("quantityTotal", "2").toInt().also { require(it >= 2) }
    private val token = value("token").removePrefix("Bearer ").also { require(it.isNotBlank()) }
    private val baseUrl = value("baseUrl")

    private val client = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(30, TimeUnit.SECONDS)
        .callTimeout(40, TimeUnit.SECONDS)
        .followRedirects(false)
        .followSslRedirects(false)
        .addInterceptor { chain ->
            chain.proceed(chain.request().newBuilder().header("Authorization", "Bearer $token").build())
        }
        .build()

    private fun retrofit(url: String): Retrofit = Retrofit.Builder()
        .baseUrl(url.trimEnd('/') + "/")
        .client(client)
        .addConverterFactory(GsonConverterFactory.create())
        .build()

    val scanner: ScannerApi = retrofit(value("scannerBaseUrl", baseUrl)).create(ScannerApi::class.java)
    val project: ProjectApi = retrofit(value("projectBaseUrl", baseUrl)).create(ProjectApi::class.java)
    val inventory: RentalProjectionApi = retrofit(value("inventoryBaseUrl", baseUrl)).create(RentalProjectionApi::class.java)

    fun eventId(step: String): String = UUID.nameUUIDFromBytes("$runId:$step".toByteArray(Charsets.UTF_8)).toString()
    private fun uuid(key: String): String = UUID.fromString(value(key)).toString()

    override fun close() {
        client.dispatcher.executorService.shutdown()
        client.connectionPool.evictAll()
    }
}

/** Additional read-only projections absent from the shipping Android DTOs. */
internal interface RentalProjectionApi {
    @GET("api/v1/rental/packing")
    suspend fun packing(@Query("project_id") project: String, @Query("packlist_id") packlist: String): Response<ApiResponse<List<PackingProjection>>>

    @GET("api/v1/equipment/{id}")
    suspend fun stock(@Path("id") id: String): Response<ApiResponse<StockProjection>>
}

internal data class PackingProjection(
    val id: String?,
    val project_id: String?,
    val packlist_id: String?,
    val equipment_id: String?,
    val allocation_id: String?,
    val quantity_packed: Int?,
    val status: String?,
    val allocation: ProjectAllocationDto?,
)

internal data class StockProjection(
    val id: String?,
    val quantity_total: Int?,
    val quantity_available: Int?,
    val quantity_blocked: Int?,
)
