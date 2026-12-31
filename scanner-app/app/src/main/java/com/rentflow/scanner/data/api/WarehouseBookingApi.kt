package com.rentflow.scanner.data.api

import com.google.gson.*
import com.google.gson.annotations.JsonAdapter
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import retrofit2.Response
import retrofit2.http.*
import java.lang.reflect.Type

@JsonAdapter(WarehouseCommandAdapter::class)
data class WarehouseCommand(val operation_id: String, val action: String, val expected_revision: Long,
    val location_id: String?, val quantity: Long, val condition: String, val reason: String, val reference: String)
class WarehouseCommandAdapter : JsonSerializer<WarehouseCommand> {
    override fun serialize(c: WarehouseCommand, type: Type, context: JsonSerializationContext): JsonElement = JsonObject().apply {
        addProperty("operation_id", c.operation_id); addProperty("action", c.action); addProperty("expected_revision", c.expected_revision)
        add("location_id", c.location_id?.let(::JsonPrimitive) ?: JsonNull.INSTANCE); addProperty("quantity", c.quantity)
        addProperty("condition", c.condition); addProperty("reason", c.reason); addProperty("reference", c.reference)
    }
}
@JsonAdapter(WarehouseReceiptAdapter::class)
data class WarehouseReceipt(val operation_id: String, val tenant_id: String, val equipment_id: String, val actor_id: String,
    val action: String, val accepted_at: String, val location_id: String?, val quantity: Long, val condition: String,
    val stock_class: String, val reason: String, val reference: String, val before: LocationStock, val after: LocationStock,
    val sha256: String, val manifest_json: String)
class WarehouseReceiptAdapter : JsonDeserializer<WarehouseReceipt> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): WarehouseReceipt {
        val o = json.asJsonObject
        fun text(key: String): String = o[key]?.let { require(it.isJsonPrimitive && it.asJsonPrimitive.isString); it.asString } ?: error(text(R.string.receipt_field_missing, key))
        val location = requireNotNull(o["location_id"]).let { if (it.isJsonNull) null else text("location_id").also(::requireUuid) }
        val quantity = requireNotNull(o["quantity"]).let { require(it.isJsonPrimitive && it.asJsonPrimitive.isNumber); it.asBigDecimal.longValueExact() }
        return WarehouseReceipt(text("operation_id"), text("tenant_id"), text("equipment_id"), text("actor_id"), text("action"),
            text("accepted_at"), location, quantity, text("condition"), text("stock_class"), text("reason"), text("reference"),
            context.deserialize(requireNotNull(o["before"]), LocationStock::class.java),
            context.deserialize(requireNotNull(o["after"]), LocationStock::class.java), text("sha256"), text("manifest_json"))
    }
}
data class WarehouseResolve(val command: WarehouseCommand)
@JsonAdapter(WarehouseResolutionAdapter::class)
data class WarehouseResolution(val operation_id: String, val tenant_id: String, val equipment_id: String, val actor_id: String,
    val action: String, val outcome: String, val resolved_at: String, val command: JsonObject, val receipt: WarehouseReceipt?)
class WarehouseResolutionAdapter : JsonDeserializer<WarehouseResolution> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): WarehouseResolution {
        val o = json.asJsonObject
        fun text(key: String): String = requireNotNull(o[key]).let { require(it.isJsonPrimitive && it.asJsonPrimitive.isString); it.asString }
        return WarehouseResolution(text("operation_id"), text("tenant_id"), text("equipment_id"), text("actor_id"), text("action"),
            text("outcome"), text("resolved_at"), requireNotNull(o["command"]).asJsonObject,
            requireNotNull(o["receipt"]).let { if (it.isJsonNull) null else context.deserialize(it, WarehouseReceipt::class.java) })
    }
}
interface WarehouseBookingApi {
    @POST("api/v1/equipment/{id}/warehouse-commands")
    suspend fun command(@Path("id") id: String, @Body command: WarehouseCommand, @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<WarehouseReceipt>>
    @POST("api/v1/equipment/{id}/warehouse-operations/{operation}/resolve")
    suspend fun resolve(@Path("id") id: String, @Path("operation") operation: String, @Body request: WarehouseResolve,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<WarehouseResolution>>
    @GET("api/v1/equipment/{id}/warehouse-history")
    suspend fun history(@Path("id") id: String, @Query("page") page: Int, @Query("per_page") perPage: Int = 50,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<List<WarehouseReceipt>>>
}
