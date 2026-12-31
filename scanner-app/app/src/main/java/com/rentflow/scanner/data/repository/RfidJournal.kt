package com.rentflow.scanner.data.repository

import android.content.Context
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton

data class RfidOwner(val server: String, val account: QueueOwner)
data class RfidSelection(val owner: RfidOwner, val snapshot: RfidSnapshot, val name: String)
data class PendingRfid(val selection: RfidSelection, val command: RfidCommand,
    val receipt: RfidReceipt? = null, val rejected: Boolean = false,
    val attempted: Boolean? = null)

/** Private durable journal, separate from booking queues and credentials. */
@Singleton
class RfidJournal @Inject constructor(@ApplicationContext context: Context) {
    private val prefs = context.getSharedPreferences("rfid_operations", Context.MODE_PRIVATE)
    private val gson = com.google.gson.GsonBuilder().serializeNulls().create()
    fun read(): PendingRfid? = prefs.getString("pending", null)?.let { gson.fromJson(it, PendingRfid::class.java) }
    fun save(pending: PendingRfid) {
        check(prefs.edit().putString("pending", gson.toJson(pending)).commit()) { text(R.string.assignment_could_not_saved_safely) }
    }
    fun clear() { check(prefs.edit().remove("pending").commit()) }
}
