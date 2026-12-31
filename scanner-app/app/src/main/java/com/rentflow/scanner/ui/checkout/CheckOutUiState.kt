package com.rentflow.scanner.ui.checkout

import android.net.Uri
import com.rentflow.scanner.data.api.AddEquipmentRequest
import com.rentflow.scanner.data.api.LocationStock
import com.rentflow.scanner.data.repository.LocationSelection
import com.rentflow.scanner.data.repository.ReturnPhotoUpload
import com.rentflow.scanner.data.repository.ScanWork
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.domain.model.Project
import com.rentflow.scanner.domain.model.ProjectEquipment
import com.rentflow.scanner.ui.components.PhotoCapture
import com.rentflow.scanner.ui.components.calendarDay
import java.time.LocalDate
import java.time.temporal.ChronoUnit

enum class ProjectUrgency { OVERDUE, TODAY, UPCOMING, NORMAL }

data class ProjectWithUrgency(
    val project: Project,
    val urgency: ProjectUrgency,
    /** Null when the project has no readable start date. */
    val daysUntilStart: Long?,
)

internal fun List<Project>.toProjectsWithUrgency(today: LocalDate = LocalDate.now()): List<ProjectWithUrgency> = map { project ->
    val days = calendarDay(project.start_date)?.let { ChronoUnit.DAYS.between(today, it) }
    val urgency = when {
        days == null -> ProjectUrgency.NORMAL
        days < 0 -> ProjectUrgency.OVERDUE
        days == 0L -> ProjectUrgency.TODAY
        days <= 2 -> ProjectUrgency.UPCOMING
        else -> ProjectUrgency.NORMAL
    }
    ProjectWithUrgency(project, urgency, days)
}.sortedBy { it.daysUntilStart ?: Long.MAX_VALUE }

/** A scanned device that is not planned; [request] is kept so that repeating it never adds it twice. */
data class AdditionalDevice(val equipment: Equipment, val request: AddEquipmentRequest? = null,
    val busy: Boolean = false, val error: String? = null)

data class CheckOutUiState(
    val projects: List<ProjectWithUrgency> = emptyList(),
    val allProjects: List<ProjectWithUrgency> = emptyList(),
    val showAllJobs: Boolean = false,
    val selectedProject: Project? = null,
    val expectedEquipmentIds: Set<String> = emptySet(),
    val expectedItems: List<ProjectEquipment> = emptyList(),
    /** Planned articles that have already left completely; only shown, never booked. */
    val issuedItems: List<ProjectEquipment> = emptyList(),
    val quantities: Map<String, Int> = emptyMap(),
    val locationSelections: Map<String, LocationSelection> = emptyMap(),
    val sources: Map<String, String?> = emptyMap(),
    val equipmentLoadFailed: Boolean = false,
    val bookingStarted: Boolean = false,
    val scannedItems: List<Equipment> = emptyList(),
    val sessionId: String? = null,
    val isLoading: Boolean = false,
    val error: String? = null,
    val completed: Boolean = false,
    val defectiveEquipment: Equipment? = null,
    val isRfidBulkActive: Boolean = false,
    val rfidResolving: Set<String> = emptySet(),
    val showSignature: Boolean = false,
    val showSummary: Boolean = false,
    val bookingConfirmed: Boolean = false,
    val protocolConfirmed: Boolean = false,
    val recoveryReady: Boolean = false,
    val restored: Boolean = false,
    val projectsLoading: Boolean = false,
    val projectsError: String? = null,
    /** Shelf codes by location ID for the packing list. */
    val locationNames: Map<String, String> = emptyMap(),
    /** Available stock by article for the packing list. */
    val shelves: Map<String, List<ShelfStock>> = emptyMap(),
    val packingSort: PackingSort = PackingSort.LOCATION,
    val onlyOpen: Boolean = false,
    /** Set when a kept list is shown because the server cannot be reached. */
    val projectsSavedAt: Long? = null,
    val listSavedAt: Long? = null,
    val additional: AdditionalDevice? = null,
    /** Additional devices the server only accepts from stock without a location. */
    val unassignedOnly: Set<String> = emptySet(),
    val canRelease: Boolean = false,
    val canPark: Boolean = false,
    val notice: String? = null,
    /** Pictures by article; they are uploaded once the booking is confirmed. */
    val photos: Map<String, List<Uri>> = emptyMap(),
    val photoCapture: PhotoCapture? = null,
    val photoUploads: List<ReturnPhotoUpload>? = null,
    val photoBusy: Boolean = false,
) {
    internal fun photosOf(equipmentId: String): List<Uri> = photos[equipmentId].orEmpty()
    internal fun withPhotos(equipmentId: String, next: List<Uri>) =
        copy(photos = if (next.isEmpty()) photos - equipmentId else photos + (equipmentId to next))
    internal val onProject: List<Equipment> get() = expectedItems.map { it.equipment }
    internal fun scanWork() = ScanWork(selectedProject?.id, expectedEquipmentIds, isRfidBulkActive)
    val scannedCount: Int get() = scannedItems.sumOf { quantities[it.id] ?: 1 }
    val expectedCount: Int get() = expectedItems.sumOf { it.unissued }
    val missingCount: Int get() = if (bookingConfirmed) expectedCount else expectedItems.sumOf { expected ->
        (expected.unissued - if (scannedItems.any { it.id == expected.equipment.id }) quantities[expected.equipment.id] ?: 1 else 0).coerceAtLeast(0)
    }

    /** Takes over the project's current material; additional devices the server does not list yet are kept. */
    internal fun withMaterial(rows: List<ProjectEquipment>, savedAt: Long?): CheckOutUiState {
        val (open, issued) = rows.partition { it.unissued > 0 }
        val extra = expectedItems.filter { it.equipment.id in unassignedOnly && open.none { row -> row.equipment.id == it.equipment.id } }
        return copy(expectedItems = open + extra, expectedEquipmentIds = (open + extra).map { it.equipment.id }.toSet(),
            issuedItems = issued.filter { row -> extra.none { it.equipment.id == row.equipment.id } }, listSavedAt = savedAt)
    }

    /** One more piece than planned, taken from stock without a location. */
    internal fun withUnassigned(equipment: Equipment): CheckOutUiState {
        val row = issuedItems.find { it.equipment.id == equipment.id } ?: ProjectEquipment(equipment, 0, 0, 0, 0, 0)
        return copy(expectedItems = expectedItems + row.copy(quantity = row.quantity + 1), expectedEquipmentIds = expectedEquipmentIds + equipment.id,
            issuedItems = issuedItems - row, unassignedOnly = unassignedOnly + equipment.id)
    }

    /** Where the article may be taken from; null stands for stock without a location. */
    internal fun issueSources(equipmentId: String): List<String?> = locationSelections[equipmentId]?.stock?.let { stock ->
        (listOf<String?>(null) + stock.locations.map { it.location_id })
            .filter { stock.quantity(it, "available") > 0 && (it == null || equipmentId !in unassignedOnly) }
    }.orEmpty()
}

internal fun LocationStock.shelves(): List<ShelfStock> =
    locations.map { ShelfStock(it.location_id, it.quantity_available) }.filter { it.available > 0 }
