package com.rentflow.scanner.data.api

import com.google.gson.*
import com.google.gson.annotations.JsonAdapter
import com.rentflow.scanner.data.preferences.QueueOwner
import retrofit2.Response
import retrofit2.http.*
import java.lang.reflect.Type

data class FlightcaseHeader(val id: String, val tenant_id: String, val name: String, val barcode: String,
    val description: String, val is_active: Boolean, val revision: Long, val created_at: String, val updated_at: String)
data class FlightcaseItem(val equipment_id: String, val name: String, val barcode: String, val rfid: RfidSnapshot, val quantity: Long)
data class FlightcaseSnapshot(val `case`: FlightcaseHeader, val items: List<FlightcaseItem>, val sha256: String, val manifest_json: String)
data class FlightcaseMeasured(val equipment_id: String, val quantity: Long?)
@JsonAdapter(FlightcaseObservationAdapter::class)
data class FlightcaseObservation(val kind: String, val value: String, val equipment_id: String?, val rfid_revision: Long? = null) {
    val key get() = "$kind:$value"
}
class FlightcaseObservationAdapter : JsonSerializer<FlightcaseObservation>, JsonDeserializer<FlightcaseObservation> {
    override fun serialize(row: FlightcaseObservation, type: Type, context: JsonSerializationContext): JsonElement = JsonObject().apply {
        addProperty("kind", row.kind); addProperty("value", row.value)
        add("equipment_id", row.equipment_id?.let(::JsonPrimitive) ?: JsonNull.INSTANCE)
        row.rfid_revision?.let { addProperty("rfid_revision", it) }
    }
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): FlightcaseObservation {
        val o = json.asJsonObject
        require(o.has("kind") && o.has("value") && o.has("equipment_id"))
        return FlightcaseObservation(o["kind"].asString, o["value"].asString,
            o["equipment_id"].let { if (it.isJsonNull) null else it.asString },
            o["rfid_revision"]?.let { require(!it.isJsonNull && it.asJsonPrimitive.isNumber); it.asBigDecimal.longValueExact() })
    }
}
data class FlightcaseCheck(val operation_id: String, val expected_revision: Long, val snapshot_sha256: String,
    val measurements: List<FlightcaseMeasured>, val observations: List<FlightcaseObservation>, val notes: String)
data class FlightcaseCheckLine(val equipment_id: String, val name: String, val barcode: String, val rfid: RfidSnapshot,
    val expected_quantity: Long, val actual_quantity: Long?, val missing_quantity: Long, val extra_quantity: Long)
data class FlightcaseReport(val id: String, val operation_id: String, val tenant_id: String, val case_id: String,
    val actor_id: String, val accepted_at: String, val status: String, val snapshot: FlightcaseSnapshot,
    val lines: List<FlightcaseCheckLine>, val observations: List<FlightcaseObservation>, val notes: String,
    val sha256: String, val manifest_json: String)

interface FlightcaseApi {
    @POST("api/v1/flightcases/operations/{operation}/resolve") suspend fun resolveOperation(@Path("operation") operation: String, @Body request: FlightcaseResolve,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<FlightcaseResolution>>
    @GET("api/v1/flightcases/catalog") suspend fun list(@Query("page") page: Int, @Query("per_page") perPage: Int = 50,
        @Query("search") search: String, @Query("active") active: String = "all", @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<List<FlightcaseHeader>>>
    @GET("api/v1/flightcases/resolve") suspend fun resolve(@Query("barcode") barcode: String,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<FlightcaseSnapshot>>
    @GET("api/v1/flightcases/{id}/snapshot") suspend fun snapshot(@Path("id") id: String,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<FlightcaseSnapshot>>
    @POST("api/v1/flightcases/{id}/checks") suspend fun check(@Path("id") id: String, @Body command: FlightcaseCheck,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<FlightcaseReport>>
    @GET("api/v1/flightcases/{id}/checks") suspend fun history(@Path("id") id: String, @Query("page") page: Int, @Query("per_page") perPage: Int = 50,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<List<FlightcaseReport>>>
}
