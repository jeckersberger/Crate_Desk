package com.rentflow.scanner.ui.checkin

import android.net.Uri
import com.rentflow.scanner.data.api.StockLocation
import com.rentflow.scanner.data.repository.ReturnPhotoUpload
import com.rentflow.scanner.data.repository.RfidOwner
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.domain.model.Project
import com.rentflow.scanner.domain.model.ProjectEquipment
import com.rentflow.scanner.ui.components.PhotoCapture

enum class ItemCondition { OK, DAMAGED, DEFECTIVE }

data class CheckInItem(
    val equipment: Equipment,
    val condition: ItemCondition = ItemCondition.OK,
    val notes: String = "",
    val photos: List<Uri> = emptyList(),
    val quantity: Int = 1,
    val locationId: String? = null,
    val allocationId: String? = null,
)

data class CheckInUiState(
    val returningToday: List<Project> = emptyList(),
    val allCheckedOut: List<Project> = emptyList(),
    val showAllJobs: Boolean = false,
    val selectedProject: Project? = null,
    val isRfidBulkActive: Boolean = false,
    val autoDetectedProject: Project? = null,
    /** The device whose scan led to [autoDetectedProject]; it is the first one of the return. */
    val autoDetectedEquipment: Equipment? = null,
    val expectedReturnCount: Int = 0,
    val expectedItems: List<ProjectEquipment> = emptyList(),
    val equipmentLoadFailed: Boolean = false,
    val bookingStarted: Boolean = false,
    val locations: List<StockLocation>? = null,
    val locationOwner: RfidOwner? = null,
    val scannedItems: List<CheckInItem> = emptyList(),
    val sessionId: String? = null,
    val isLoading: Boolean = false,
    val error: String? = null,
    val completed: Boolean = false,
    val photoTargetIndex: Int = -1,
    val photoCapture: PhotoCapture? = null,
    val photoUploads: List<ReturnPhotoUpload>? = null,
    val photoBusy: Boolean = false,
    val showSignature: Boolean = false,
    val showSummary: Boolean = false,
    val bookingConfirmed: Boolean = false,
    val protocolConfirmed: Boolean = false,
    val recoveryReady: Boolean = false,
    val restored: Boolean = false,
    val jobsLoading: Boolean = false,
    val jobsError: String? = null,
    /** Set when a kept list is shown because the server cannot be reached. */
    val jobsSavedAt: Long? = null,
    val listSavedAt: Long? = null,
    val canRelease: Boolean = false,
    val canPark: Boolean = false,
    val notice: String? = null,
)

/** Name and number of everything that has neither come back nor been scanned now. */
internal fun CheckInUiState.stillOpen(): List<Pair<String, Int>> = expectedItems.mapNotNull { row ->
    val left = row.outstanding - scannedItems.filter { it.equipment.id == row.equipment.id }.sumOf { it.quantity }
    if (left > 0) row.equipment.title to left else null
}

/** The scan that led to the project counts, as long as the device is still out there. */
internal fun firstReturned(rows: List<ProjectEquipment>, first: Equipment?): List<CheckInItem> =
    rows.filter { it.equipment.id == first?.id && it.outstanding > 0 }.take(1).map { CheckInItem(it.equipment) }
