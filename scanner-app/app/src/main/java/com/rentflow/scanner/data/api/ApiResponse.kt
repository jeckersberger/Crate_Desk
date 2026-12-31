package com.rentflow.scanner.data.api

import com.rentflow.scanner.BuildConfig
import com.google.gson.JsonElement
import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text

data class ApiResponse<T>(
    val data: T?,
    val message: String?,
    val error: JsonElement? = null,
    val code: String? = null,
    val meta: PageMeta? = null,
)

@com.google.gson.annotations.JsonAdapter(PageMetaAdapter::class)
data class PageMeta(val page: Int, val per_page: Int, val total: Long?)

class PageMetaAdapter : com.google.gson.JsonDeserializer<PageMeta> {
    override fun deserialize(json: JsonElement, type: java.lang.reflect.Type,
        context: com.google.gson.JsonDeserializationContext): PageMeta {
        val o = json.asJsonObject
        fun number(key: String): java.math.BigDecimal {
            val value = o[key] ?: error(text(R.string.page_information_missing, key))
            require(value.isJsonPrimitive && value.asJsonPrimitive.isNumber)
            return value.asBigDecimal
        }
        return PageMeta(number("page").intValueExact(), number("per_page").intValueExact(),
            if (o.has("total")) number("total").longValueExact() else null)
            .also { require(it.page > 0 && it.per_page > 0 && (it.total == null || it.total >= 0)) }
    }
}

data class LoginResponse(
    val tokens: AuthTokens? = null,
    val user: LoginUser? = null,
)

data class AuthTokens(
    val access_token: String? = null,
    val refresh_token: String? = null,
    val expires_at: String? = null,
)

data class LoginUser(
    val id: String? = null,
    val email: String? = null,
    val first_name: String = "",
    val last_name: String = "",
    val roles: List<String> = emptyList(),
    val role: String? = null,
    val tenant_id: String? = null,
)

data class LoginRequest(
    val email: String,
    val password: String,
    val tenant_slug: String,
)

data class RefreshRequest(
    val refresh_token: String,
)

data class QrLoginRequest(
    val qr_token: String,
)

data class SessionCreateRequest(
    val session_type: String,
    val project_id: String? = null,
)

@com.google.gson.annotations.JsonAdapter(ResolvedEquipmentAdapter::class)
data class ResolvedEquipment(
    val found: Boolean,
    val equipment: EquipmentDto? = null,
)

data class EquipmentDto(
    val id: String,
    val barcode: String = "",
    val name: String = "",
    val status: String = "available",
    val category_id: String? = null,
    val location_id: String? = null,
    val rfid_tag: String? = null,
    val is_active: Boolean? = null,
    val serial_number: String? = null,
    val notes: String? = null,
    val quantity_total: Long? = null,
    val quantity_available: Long? = null,
    val quantity_blocked: Long? = null,
    val holds: List<EquipmentHoldDto>? = null,
    val loan: EquipmentLoanDto? = null,
) {
    val title: String get() = com.rentflow.scanner.domain.model.loanTitle(name, loan?.partner)
    fun hasCode(code: String, rfid: Boolean): Boolean = if (rfid) rfid_tag == code || loan?.rfid_tag == code else barcode == code || loan?.barcode == code
}

/** Borrowed from a partner company, with the codes the partner put on the device. */
data class EquipmentLoanDto(val partner: String? = null, val from: String? = null, val until: String? = null,
    val barcode: String? = null, val rfid_tag: String? = null)

data class EquipmentHoldDto(val reason: String? = null, val quantity: Int? = null, val active: Boolean? = null)

data class ScanEventDto(
    val id: String,
    val barcode: String = "",
    val action: String = "scan",
    val timestamp: String,
)

data class SessionDto(
    val id: String,
    val session_type: String,
    val started_at: String,
    val project_id: String? = null,
    val tenant_id: String? = null,
    val started_by: String? = null,
    val status: String? = null,
)

data class BulkScanEvent(
    val event_id: String,
    val device_id: String,
    val barcode: String,
    val action: String,
    val timestamp: String,
    val equipment_id: String? = null,
    val project_id: String? = null,
    val condition_rating: Int? = null,
    val condition_notes: String? = null,
    val quantity: Int = 1,
    val disposition: String = if (action == "checkin") "serviceable" else "",
    val location_id: String? = null,
    val source_unassigned: Boolean = false,
    val allocation_id: String? = null,
    val server_url: String? = null,
)

data class BulkSyncRequest(val events: List<BulkScanEvent>)

data class BulkSyncResponse(
    val inserted: Int,
    val skipped: Int,
    val total: Int,
    val events: List<BookingReceipt>? = null,
    /** One outcome per event in the order sent; missing on older servers. */
    val results: List<BulkEventResult>? = null,
)

data class BulkEventResult(
    val event_id: String? = null,
    val status: String? = null,
    val code: String? = null,
    val message: String? = null,
)

internal fun BulkSyncResponse?.acknowledges(expected: Int): Boolean =
    this != null && expected > 0 && total == expected && inserted >= 0 && skipped >= 0 &&
        inserted.toLong() + skipped.toLong() == expected.toLong()

data class DeviceRegistration(
    val device_id: String,
    val device_name: String,
    val device_type: String = "cf-h906",
    val fcm_token: String? = null,
    val app_version: String = BuildConfig.VERSION_NAME,
    val app_version_code: Int = BuildConfig.VERSION_CODE,
)

data class RingCommandResponse(
    val ring_requested: Boolean = false,
    /** Set while an update requested on the server is not installed yet; it identifies the request. */
    val update_requested_at: String? = null,
)
