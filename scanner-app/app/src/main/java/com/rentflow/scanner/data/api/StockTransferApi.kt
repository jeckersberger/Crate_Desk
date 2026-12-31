package com.rentflow.scanner.data.api

import com.google.gson.*
import com.google.gson.annotations.JsonAdapter
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import retrofit2.Response
import retrofit2.http.*
import java.lang.reflect.Type
import java.time.Instant

data class TransferPlan(val equipment_id: String, val from_location_id: String, val to_location_id: String,
    val stock_class: String, val quantity: Long)
data class TransferCreate(val operation_id: String, val items: List<TransferPlan>, val notes: String = "")
data class TransferRevision(val equipment_id: String, val expected_revision: Long)
data class TransferItem(val line_id: String, val quantity_available: Long? = null, val quantity_blocked: Long? = null, val quantity: Long? = null)
@JsonAdapter(TransferCommandAdapter::class)
data class TransferCommand(val operation_id: String, val action: String, val expected_revision: Long, val reason: String,
    val expected_stock_revisions: List<TransferRevision> = emptyList(), val items: List<TransferItem> = emptyList())
data class TransferHeader(val id: String, val tenant_id: String, val status: String, val revision: Long, val line_count: Int,
    val created_by: String, val created_at: String, val dispatched_by: String?, val dispatched_at: String?,
    val completed_by: String?, val completed_at: String?, val notes: String)
data class TransferLine(val id: String, val equipment_id: String, val from_location_id: String, val to_location_id: String,
    val stock_class: String, val quantity: Long, val equipment_name: String, val barcode: String,
    val quantity_dispatched: Long, val received_available: Long, val received_blocked: Long,
    val returned_available: Long, val returned_blocked: Long, val quantity_lost: Long, val quantity_in_transit: Long) {
    fun plan() = TransferPlan(equipment_id, from_location_id, to_location_id, stock_class, quantity)
}
data class TransferEquipment(val equipment_id: String, val stock: LocationStock)
@JsonAdapter(TransferDetailAdapter::class)
data class TransferDetail(val transfer: TransferHeader, val lines: List<TransferLine>, val equipment: List<TransferEquipment>, val last_receipt: TransferReceipt?)
@JsonAdapter(TransferReceiptAdapter::class)
data class TransferReceipt(val operation_id: String, val action: String, val transfer_id: String, val actor_id: String,
    val accepted_at: String, val reason: String, val transfer: TransferHeader, val lines: List<TransferLine>, val changes: List<CountChange>)

class TransferCommandAdapter : JsonSerializer<TransferCommand>, JsonDeserializer<TransferCommand> {
    override fun serialize(c: TransferCommand, type: Type, context: JsonSerializationContext): JsonElement = JsonObject().apply {
        addProperty("operation_id", c.operation_id); addProperty("action", c.action); addProperty("expected_revision", c.expected_revision); addProperty("reason", c.reason)
        if (c.action != "cancel") add("expected_stock_revisions", context.serialize(c.expected_stock_revisions))
        if (c.action in listOf("receive", "return_to_source", "resolve_loss")) add("items", JsonArray().apply {
            c.items.forEach { item -> add(JsonObject().apply {
                addProperty("line_id", item.line_id)
                if (c.action == "resolve_loss") addProperty("quantity", item.quantity ?: error(text(R.string.quantity_missing)))
                else { addProperty("quantity_available", item.quantity_available ?: error(text(R.string.quantity_missing))); addProperty("quantity_blocked", item.quantity_blocked ?: error(text(R.string.quantity_missing))) }
            }) }
        })
    }
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): TransferCommand {
        val o = json.asJsonObject
        return TransferCommand(o["operation_id"].asString, o["action"].asString, o["expected_revision"].asLong, o["reason"].asString,
            o["expected_stock_revisions"]?.asJsonArray?.map { context.deserialize(it, TransferRevision::class.java) } ?: emptyList(),
            o["items"]?.asJsonArray?.map { context.deserialize(it, TransferItem::class.java) } ?: emptyList())
    }
}
private fun JsonObject.required(vararg fields: String) { fields.forEach { require(has(it)) { text(R.string.transfer_field_missing, it) } } }
private fun header(json: JsonElement, context: JsonDeserializationContext): TransferHeader {
    val o = json.asJsonObject; o.required("id", "tenant_id", "status", "revision", "line_count", "created_by", "created_at", "notes", "dispatched_by", "dispatched_at", "completed_by", "completed_at")
    listOf("revision", "line_count").forEach { require(o[it].asJsonPrimitive.isNumber && o[it].asBigDecimal.longValueExact() > 0) }
    return context.deserialize<TransferHeader>(json, TransferHeader::class.java).also {
        requireUuid(it.id); requireUuid(it.tenant_id); requireUuid(it.created_by); Instant.parse(it.created_at)
        require(it.revision > 0 && it.line_count in 1..200 && it.status in listOf("planned", "in_transit", "completed", "cancelled"))
        require((it.dispatched_by == null) == (it.dispatched_at == null) && (it.completed_by == null) == (it.completed_at == null))
        it.dispatched_by?.let(::requireUuid); it.completed_by?.let(::requireUuid)
        it.dispatched_at?.let(Instant::parse); it.completed_at?.let(Instant::parse)
    }
}
private fun lines(json: JsonElement, context: JsonDeserializationContext): List<TransferLine> = json.asJsonArray.map { row ->
    val o = row.asJsonObject
    o.required("id", "equipment_id", "from_location_id", "to_location_id", "stock_class", "quantity", "equipment_name", "barcode")
    val quantities = listOf("quantity", "quantity_dispatched", "received_available", "received_blocked", "returned_available", "returned_blocked", "quantity_lost", "quantity_in_transit")
    o.required(*quantities.toTypedArray())
    quantities.forEach { require(o[it].asJsonPrimitive.isNumber && o[it].asBigDecimal.longValueExact() in 0..Int.MAX_VALUE.toLong()) }
    context.deserialize<TransferLine>(row, TransferLine::class.java).also {
        listOf(it.id, it.equipment_id, it.from_location_id, it.to_location_id).forEach(::requireUuid)
        require(it.from_location_id != it.to_location_id && it.quantity > 0 && it.stock_class in listOf("available", "blocked"))
        require(it.quantity_dispatched == it.received_available + it.received_blocked + it.returned_available + it.returned_blocked + it.quantity_lost + it.quantity_in_transit)
        require(it.quantity_dispatched == 0L || it.quantity_dispatched == it.quantity)
        if (it.stock_class == "blocked") require(it.received_available == 0L && it.returned_available == 0L)
    }
}.also { require(it.map { l -> l.id }.distinct().size == it.size) }
private fun validateTransferState(header: TransferHeader, lines: List<TransferLine>) {
    require(header.line_count == lines.size)
    when (header.status) {
        "planned", "cancelled" -> require(lines.all { it.quantity_dispatched == 0L } && header.dispatched_by == null)
        "in_transit" -> require(lines.all { it.quantity_dispatched == it.quantity } && lines.any { it.quantity_in_transit > 0 } && header.dispatched_by != null)
        "completed" -> require(lines.all { it.quantity_dispatched == it.quantity && it.quantity_in_transit == 0L } && header.dispatched_by != null)
    }
    require((header.status in listOf("completed", "cancelled")) == (header.completed_by != null))
}
class TransferDetailAdapter : JsonDeserializer<TransferDetail> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): TransferDetail {
        val o = json.asJsonObject; o.required("transfer", "lines", "equipment", "last_receipt")
        val h = header(o["transfer"], context); val lines = lines(o["lines"], context)
        validateTransferState(h, lines)
        val equipment = o["equipment"].asJsonArray.map { context.deserialize<TransferEquipment>(it, TransferEquipment::class.java) }
        require(equipment.map { it.equipment_id }.toSet() == lines.map { it.equipment_id }.toSet() && equipment.map { it.equipment_id }.distinct().size == equipment.size)
        require(equipment.all { it.equipment_id == it.stock.equipment_id })
        val receipt = if (o["last_receipt"].isJsonNull) null else context.deserialize<TransferReceipt>(o["last_receipt"], TransferReceipt::class.java)
        receipt?.let {
            require(it.transfer_id == h.id && it.transfer.id == h.id && it.transfer.tenant_id == h.tenant_id && it.transfer.revision <= h.revision)
            require(it.transfer.created_by == h.created_by && it.transfer.created_at == h.created_at && it.transfer.notes == h.notes)
        }
        return TransferDetail(h, lines, equipment, receipt)
    }
}
class TransferReceiptAdapter : JsonDeserializer<TransferReceipt> {
    override fun deserialize(json: JsonElement, type: Type, context: JsonDeserializationContext): TransferReceipt {
        val o = json.asJsonObject; o.required("operation_id", "action", "transfer_id", "actor_id", "accepted_at", "reason", "transfer", "lines", "changes")
        return TransferReceipt(o["operation_id"].asString.also(::requireUuid), o["action"].asString, o["transfer_id"].asString.also(::requireUuid),
            o["actor_id"].asString.also(::requireUuid), o["accepted_at"].asString.also { Instant.parse(it) }, o["reason"].asString,
            header(o["transfer"], context), lines(o["lines"], context), o["changes"].asJsonArray.map { context.deserialize(it, CountChange::class.java) }).also {
                require(it.transfer_id == it.transfer.id)
                validateTransferState(it.transfer, it.lines)
            }
    }
}
interface StockTransferApi {
    @GET("api/v1/stock-transfers") suspend fun list(@Query("page") page: Int, @Query("per_page") perPage: Int = 100,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<List<TransferHeader>>>
    @GET("api/v1/stock-transfers/{id}") suspend fun detail(@Path("id") id: String, @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<TransferDetail>>
    @POST("api/v1/stock-transfers") suspend fun create(@Body command: TransferCreate, @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<TransferReceipt>>
    @POST("api/v1/stock-transfers/{id}/commands") suspend fun command(@Path("id") id: String, @Body command: TransferCommand,
        @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<TransferReceipt>>
}
