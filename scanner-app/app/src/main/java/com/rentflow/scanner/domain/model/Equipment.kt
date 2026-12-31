package com.rentflow.scanner.domain.model

import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text

data class Equipment(
    val id: String,
    val barcode: String,
    val name: String,
    val category: String,
    val status: EquipmentStatus,
    val location: String?,
    val projectName: String?,
    val projectId: String? = null,
    val rfidTag: String?,
    val imageUrl: String?,
    /** Only filled where a single device is looked at. */
    val details: EquipmentDetails? = null,
    /** Set if the device is only borrowed from a partner company. */
    val loan: DeviceLoan? = null,
) {
    /** Name with origin, so that a borrowed device is never taken for an own one. */
    val title: String get() = loanTitle(name, loan?.partner)
    /** The code on the label; a borrowed device keeps the one of its owner. */
    val label: String get() = barcode.ifBlank { loan?.barcode.orEmpty() }
    val tag: String? get() = rfidTag ?: loan?.rfidTag
    fun hasCode(code: String, rfid: Boolean): Boolean =
        code.isNotBlank() && if (rfid) rfidTag == code || loan?.rfidTag == code else barcode == code || loan?.barcode == code
}

data class DeviceLoan(val partner: String, val until: String? = null, val barcode: String? = null, val rfidTag: String? = null)

internal fun loanTitle(name: String, partner: String?): String =
    if (partner == null) name else text(R.string.loaned_device_name, name, partner)

/** Whether [code] was read already; not if another of the [known] devices carries it too and is still missing. */
internal fun alreadyRead(code: String, rfid: Boolean, scanned: List<Equipment>, known: List<Equipment>): Boolean =
    scanned.any { it.hasCode(code, rfid) } && known.none { it.hasCode(code, rfid) && scanned.none { done -> done.id == it.id } }

data class EquipmentDetails(val serialNumber: String?, val notes: String?, val holds: List<String>)

enum class EquipmentStatus {
    AVAILABLE, CHECKED_OUT, IN_MAINTENANCE, DAMAGED, RETIRED, IN_TRANSIT, UNKNOWN
}
