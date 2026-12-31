package com.rentflow.scanner.data.repository

import android.content.Context
import com.google.gson.Gson
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.BulkScanEvent
import com.rentflow.scanner.data.api.FinalizeBookingRequest
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton

data class BookingProtocol(val key: String, val owner: RfidOwner, val kind: String, val originalSession: String,
    val remoteSession: String, val projectName: String?, val request: FinalizeBookingRequest? = null,
    val events: List<BulkScanEvent>? = null, val receipt: String? = null, val error: String? = null)

fun protocolKey(owner: RfidOwner, kind: String, session: String): String = UUID.nameUUIDFromBytes(
    "${owner.server}:${owner.account.tenantId}:${owner.account.userId}:$kind:$session".toByteArray(Charsets.UTF_8)).toString()

@Singleton
class BookingProtocolJournal @Inject constructor(@ApplicationContext context: Context) {
    private val prefs = context.getSharedPreferences("booking_protocols", Context.MODE_PRIVATE)
    private val gson = Gson()
    private val updates = MutableStateFlow(0L)
    val changes: StateFlow<Long> = updates
    @Synchronized fun all(): List<BookingProtocol> = prefs.all.values.filterIsInstance<String>().map { gson.fromJson(it, BookingProtocol::class.java) }
    @Synchronized fun save(value: BookingProtocol) {
        check(prefs.edit().putString(value.key, gson.toJson(value)).commit()) { text(R.string.handover_record_could_not_saved_on) }
        updates.value++
    }
    /** Drops the entry of a booking that was refused completely; confirmed receipts are never removed. */
    @Synchronized fun removeOpen(key: String) {
        val open = all().any { it.key == key && it.receipt == null && it.request == null }
        if (open) { check(prefs.edit().remove(key).commit()) { text(R.string.handover_record_could_not_updated) }; updates.value++ }
    }
    fun confirmed(owner: RfidOwner, kind: String, session: String): Boolean = all().any {
        it.key == protocolKey(owner, kind, session) && it.receipt != null
    }
}
