package com.rentflow.scanner.data.api

import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import okhttp3.RequestBody
import retrofit2.Response
import retrofit2.http.*

interface ReturnPhotoApi {
    @PUT("api/v1/scanner/events/{eventID}/photos/{photoID}")
    suspend fun upload(@Path("eventID") eventId: String, @Path("photoID") photoId: String,
        @Body body: RequestBody, @Tag owner: QueueOwner, @Tag server: RfidServer): Response<ApiResponse<ReturnPhotoReceipt>>
}

@com.google.gson.annotations.JsonAdapter(ReturnPhotoReceiptAdapter::class)
data class ReturnPhotoReceipt(
    val id: String, val event_id: String, val tenant_id: String, val equipment_id: String,
    val project_id: String?, val session_id: String?, val uploaded_by: String, val sha256: String,
    val content_type: String, val byte_size: Long, val width: Int, val height: Int,
    val created_at: String, val occurred_at: String, val condition_rating: Int?,
    val condition_notes: String, val disposition: String, val quantity: Int, val allocation_id: String?,
)

class ReturnPhotoReceiptAdapter : com.google.gson.TypeAdapter<ReturnPhotoReceipt>() {
    override fun write(out: com.google.gson.stream.JsonWriter, value: ReturnPhotoReceipt?) {
        if (value == null) { out.nullValue(); return }
        // Serialize a plain field map to avoid recursively invoking this adapter.
        val fields = ReturnPhotoReceipt::class.java.declaredFields.filterNot { java.lang.reflect.Modifier.isStatic(it.modifiers) }
            .associate { it.isAccessible = true; it.name to it.get(value) }
        val previous = out.serializeNulls
        out.serializeNulls = true
        try { com.google.gson.internal.Streams.write(com.google.gson.GsonBuilder().serializeNulls().create().toJsonTree(fields), out) }
        finally { out.serializeNulls = previous }
    }
    override fun read(input: com.google.gson.stream.JsonReader): ReturnPhotoReceipt {
        val value = com.google.gson.JsonParser.parseReader(input).asJsonObject
        fun field(key: String) = requireNotNull(value[key]) { text(R.string.photo_receipt_field_missing, key) }
        fun text(key: String): String = field(key).let { require(it.isJsonPrimitive && it.asJsonPrimitive.isString); it.asString }
        fun optional(key: String): String? = if (field(key).isJsonNull) null else text(key)
        fun number(key: String): Long = field(key).let { require(it.isJsonPrimitive && it.asJsonPrimitive.isNumber); it.asString.toLong() }
        fun integer(key: String): Int = number(key).also { require(it in Int.MIN_VALUE..Int.MAX_VALUE) }.toInt()
        return ReturnPhotoReceipt(text("id"), text("event_id"), text("tenant_id"), text("equipment_id"), optional("project_id"),
            optional("session_id"), text("uploaded_by"), text("sha256"), text("content_type"), number("byte_size"), integer("width"),
            integer("height"), text("created_at"), text("occurred_at"), if (field("condition_rating").isJsonNull) null else integer("condition_rating"),
            text("condition_notes"), text("disposition"), integer("quantity"), optional("allocation_id"))
    }
}
