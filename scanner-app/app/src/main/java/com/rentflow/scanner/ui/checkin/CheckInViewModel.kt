package com.rentflow.scanner.ui.checkin

import android.content.Context
import android.net.Uri
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.hardware.HardwareScanner
import com.rentflow.scanner.data.hardware.ScanFeedback
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.util.ImageCompressor
import com.rentflow.scanner.data.repository.ProjectRepository
import com.rentflow.scanner.data.repository.ScannerRepository
import com.rentflow.scanner.data.repository.BookingOutcome
import com.rentflow.scanner.data.repository.ReturnPhotoRepository
import com.rentflow.scanner.data.repository.BookingProtocolRepository
import com.rentflow.scanner.data.repository.BookingRecovery
import com.rentflow.scanner.data.repository.LocationStockRepository
import com.rentflow.scanner.data.repository.RfidOwner
import com.rentflow.scanner.data.repository.ReturnScanItem
import com.rentflow.scanner.data.repository.ScanWork
import com.rentflow.scanner.data.repository.orKept
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.domain.model.Project
import com.rentflow.scanner.domain.model.alreadyRead
import com.rentflow.scanner.i18n.text
import com.rentflow.scanner.ui.components.PhotoCapture
import com.rentflow.scanner.ui.components.releaseNotice
import dagger.hilt.android.lifecycle.HiltViewModel
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import javax.inject.Inject
import java.util.UUID

@HiltViewModel
class CheckInViewModel @Inject constructor(
    @ApplicationContext private val context: Context,
    private val scannerRepository: ScannerRepository,
    private val projectRepository: ProjectRepository,
    private val locationStocks: LocationStockRepository,
    private val hardwareScanner: HardwareScanner,
    private val settingsDataStore: SettingsDataStore,
    private val scanFeedback: ScanFeedback,
    private val recovery: BookingRecovery,
    private val protocols: BookingProtocolRepository,
    private val photos: ReturnPhotoRepository,
) : ViewModel() {
    private val _uiState = MutableStateFlow(CheckInUiState())
    val uiState: StateFlow<CheckInUiState> = _uiState

    private suspend fun stillCurrent(session: String): Boolean {
        if (_uiState.value.sessionId != session) return false
        if (recovery.current("checkin", session)) return true
        _uiState.value = _uiState.value.copy(isLoading = false, recoveryReady = false,
            error = text(R.string.open_saved_booking_again_with_original))
        return false
    }
    private var recoveryOwner: RfidOwner? = null
    private fun publish(transform: (CheckInUiState) -> CheckInUiState) {
        if (_uiState.value.completed) return
        val next = transform(_uiState.value)
        try {
            val scope = recoveryOwner
            if (next.sessionId != null && scope != null) recovery.save("checkin", next.sessionId, scope, next)
            _uiState.value = next
        } catch (e: Exception) { _uiState.value = _uiState.value.copy(error = e.message, isLoading = false, recoveryReady = false) }
    }
    fun discardDraft() { if (_uiState.value.isLoading) return; stopRfidBulk(); viewModelScope.launch {
        try { recovery.discard("checkin"); _uiState.value = CheckInUiState(recoveryReady = true); loadJobs(); loadLocations() }
        catch (e: Exception) { publish { it.copy(error = e.message) } }
    } }
    /** Ends a booking the server refused; only offered when every position is decided. */
    fun releaseRejected() { if (_uiState.value.isLoading) return; viewModelScope.launch {
        try {
            val booked = recovery.releaseRejected("checkin")
            _uiState.value = CheckInUiState(recoveryReady = true, notice = releaseNotice(booked)); loadJobs(); loadLocations()
        } catch (e: Exception) { publish { it.copy(error = e.message) } }
    } }

    /** The server was not reachable: the booking stays in the queue and the next project can start. */
    fun parkBooking() { if (_uiState.value.isLoading) return; viewModelScope.launch {
        try {
            recovery.park("checkin"); scannerRepository.sendQueued()
            _uiState.value = CheckInUiState(recoveryReady = true, notice = text(R.string.booking_set_aside)); loadJobs(); loadLocations()
        } catch (e: Exception) { publish { it.copy(error = e.message) } }
    } }

    fun retryPhotos() { if (_uiState.value.photoBusy) return; viewModelScope.launch {
        publish { it.copy(photoBusy = true) }
        try { val uploaded = photos.uploadPending(); publish { it.copy(photoUploads = uploaded, photoBusy = false) } }
        catch (e: Exception) { publish { it.copy(error = e.message, photoBusy = false) } }
    } }
    private val repeats = com.rentflow.scanner.data.hardware.RfidRepeatFilter()

    init {
        viewModelScope.launch { recovery.ownerChanges.collect { scope ->
            if (recoveryOwner != null && scope != recoveryOwner) _uiState.value = _uiState.value.copy(
                photoUploads = null, photoBusy = false, recoveryReady = false, isLoading = false,
                error = text(R.string.account_or_server_changed_continue_original))
        } }
        viewModelScope.launch { photos.changes.collect {
            runCatching { photos.photos() }.onSuccess { rows -> publish { it.copy(photoUploads = rows) } }
        } }

        viewModelScope.launch {
            try {
                recoveryOwner = recovery.owner()
                val saved = recovery.restore("checkin")
                if (saved != null) {
                    val restored = recovery.decode(saved, CheckInUiState::class.java)
                    _uiState.value = restored.copy(isLoading = false, recoveryReady = true, restored = true,
                        bookingStarted = saved.frozenIds.isNotEmpty(), bookingConfirmed = saved.confirmed || restored.bookingConfirmed,
                        completed = false, showSignature = false, error = null, photoTargetIndex = -1, photoCapture = if (saved.frozenIds.isEmpty()) restored.photoCapture else null, photoBusy = false,
                        isRfidBulkActive = false, canRelease = recovery.releasable("checkin"), canPark = recovery.parkable("checkin"), notice = null)
                } else _uiState.value = _uiState.value.copy(recoveryReady = true)
            } catch (e: Exception) { _uiState.value = _uiState.value.copy(error = e.message, recoveryReady = false) }
        }

        loadJobs()
        loadLocations()
        viewModelScope.launch {
            val mode = settingsDataStore.scanMode.first()
            hardwareScanner.initBarcodeScan()
            if (mode == SettingsDataStore.SCAN_MODE_RFID) hardwareScanner.prepareRfid()
        }
        viewModelScope.launch {
            hardwareScanner.barcodeScanEvents.collect { event ->
                onBarcodeScanned(event.barcode)
            }
        }
        viewModelScope.launch {
            hardwareScanner.rfidReadEvents.collect { event ->
                if (!repeats.isNew(event.epc)) return@collect
                scanFeedback.onRfidTagFound()
                onBarcodeScanned(event.epc, true)
            }
        }
    }

    fun loadLocations() {
        if (_uiState.value.bookingStarted) return
        viewModelScope.launch {
            try {
                val owner = locationStocks.owner()
                val locations = locationStocks.catalogOrKept()
                check(locationStocks.owner() == owner) { text(R.string.account_or_server_changed) }
                publish { it.copy(locations = locations, locationOwner = owner) }
            } catch (e: Exception) { publish { it.copy(error = e.message, locations = null) } }
        }
    }
    fun selectDestination(index: Int, location: String?) {
        val state = _uiState.value
        if (state.bookingStarted || state.isLoading || state.locations == null) return
        if (location != null && state.locations.none { it.id == location && it.is_active }) return
        publish { it.copy(scannedItems = it.scannedItems.mapIndexed { i, item -> if (i == index) item.copy(locationId = location) else item }) }
    }

    fun loadJobs() {
        viewModelScope.launch {
            publish { it.copy(jobsLoading = true, jobsError = null) }
            projectRepository.listReturningToday().fold(
                onSuccess = { publish { s -> s.copy(returningToday = it, jobsLoading = false, jobsSavedAt = projectRepository.returnsSavedAt()) } },
                onFailure = { e -> publish { it.copy(jobsLoading = false, jobsError = e.message ?: text(R.string.returns_could_not_loaded)) } },
            )
        }
    }

    fun toggleShowAll() {
        val current = _uiState.value
        if (!current.showAllJobs && current.allCheckedOut.isEmpty()) {
            viewModelScope.launch {
                publish { it.copy(isLoading = true, jobsError = null) }
                projectRepository.listCheckedOut().fold(
                    onSuccess = { projects ->
                        publish { it.copy(allCheckedOut = projects, showAllJobs = true, isLoading = false, jobsSavedAt = projectRepository.returnsSavedAt()) }
                    },
                    onFailure = { e ->
                        publish { it.copy(isLoading = false, jobsError = e.message ?: text(R.string.returns_could_not_loaded)) }
                    },
                )
            }
        } else {
            publish { it.copy(showAllJobs = !it.showAllJobs) }
        }
    }

    fun toggleRfidBulk() {
        val current = _uiState.value
        if (current.sessionId == null || current.bookingStarted || current.isLoading) return
        if (current.isRfidBulkActive) hardwareScanner.stopRfid() else hardwareScanner.startRfidBulkRead()
        publish { it.copy(isRfidBulkActive = !current.isRfidBulkActive) }
    }

    fun stopRfidBulk() {
        if (!_uiState.value.isRfidBulkActive) return
        hardwareScanner.stopRfid()
        publish { it.copy(isRfidBulkActive = false) }
    }

    fun selectProject(project: Project) = startReturn(project, null)

    /** [first] is the device whose scan led to the project, so nobody has to scan it twice. */
    private fun startReturn(project: Project, first: Equipment?) {
        if (!_uiState.value.recoveryReady || _uiState.value.isLoading || _uiState.value.bookingStarted) return
        if (_uiState.value.sessionId != null && !_uiState.value.equipmentLoadFailed) {
            publish { it.copy(error = text(R.string.continue_or_discard_saved_draft)) }; return
        }
        val originalSession = _uiState.value.sessionId ?: "local-${UUID.randomUUID()}"
        repeats.reset()
        publish { it.copy(selectedProject = project, isLoading = true, sessionId = originalSession,
            expectedItems = emptyList(), expectedReturnCount = 0, scannedItems = emptyList(), equipmentLoadFailed = false, error = null, notice = null) }
        viewModelScope.launch {
            val loaded = projectRepository.listProjectEquipment(project.id)
            if (!stillCurrent(originalSession)) return@launch
            loaded.fold(
                onSuccess = { rows -> publish { it.copy(expectedItems = rows.filter { row -> row.outstanding > 0 },
                    expectedReturnCount = rows.sumOf { row -> row.outstanding }, listSavedAt = projectRepository.equipmentSavedAt(project.id),
                    scannedItems = firstReturned(rows, first)) } },
                onFailure = { error -> publish { it.copy(equipmentLoadFailed = true, isLoading = false, error = error.message) } },
            )
            if (loaded.isFailure) return@launch
            scannerRepository.createSession("checkin", project.id).fold(
                onSuccess = { session -> if (!stillCurrent(originalSession)) return@fold; recovery.replaceSession("checkin", originalSession, session.id); publish { it.copy(sessionId = session.id, isLoading = false) } },
                onFailure = {
                    if (!stillCurrent(originalSession)) return@fold
                    publish { it.copy(sessionId = originalSession, isLoading = false) }
                },
            )
        }
    }

    private fun onBarcodeScanned(barcode: String, rfid: Boolean = false) {
        val state = _uiState.value
        val bulkRfid = rfid && state.isRfidBulkActive
        if (!state.recoveryReady || state.isLoading || state.equipmentLoadFailed || state.bookingStarted ||
            state.bookingConfirmed || state.showSummary || state.completed) return
        if (alreadyRead(barcode, rfid, state.scannedItems.map { it.equipment }, state.expectedItems.map { it.equipment })) return
        val work = ScanWork(state.selectedProject?.id, state.expectedItems.map { it.equipment.id }.toSet(), bulkRfid)

        // Auto-detect project when no project selected yet
        if (state.selectedProject == null && state.sessionId == null) {
            if (state.autoDetectedProject != null) return
            viewModelScope.launch {
                resolve(barcode, rfid, ScanWork()).fold(
                    onSuccess = { equipment ->
                        scanFeedback.onScanSuccess()
                        projectRepository.findOutstandingProject(equipment.id).fold(
                            onSuccess = { project ->
                                if (project == null) {
                                    scanFeedback.onScanError()
                                    publish { it.copy(error = text(R.string.there_no_open_return_item)) }
                                } else publish { it.copy(autoDetectedProject = project, autoDetectedEquipment = equipment, error = null) }
                            },
                            onFailure = { error ->
                                scanFeedback.onScanError()
                                publish { it.copy(error = error.message) }
                            },
                        )
                    },
                    onFailure = { e ->
                        scanFeedback.onScanError()
                        publish { it.copy(error = e.message) }
                    },
                )
            }
            return
        }

        if (state.sessionId == null) return

        viewModelScope.launch {
            resolve(barcode, rfid, work).fold(
                onSuccess = { equipment ->
                    if (_uiState.value.sessionId != state.sessionId || _uiState.value.bookingStarted ||
                        _uiState.value.bookingConfirmed || _uiState.value.showSummary || _uiState.value.completed) return@fold
                    publish { current ->
                        when {
                            current.sessionId != state.sessionId || current.bookingStarted || current.bookingConfirmed ||
                                current.showSummary || current.completed -> current
                            current.scannedItems.any { it.equipment.id == equipment.id } -> current.copy(error = null)
                            current.expectedItems.none { it.equipment.id == equipment.id && it.outstanding > 0 } -> {
                                if (bulkRfid) current
                                else {
                                    scanFeedback.onScanError()
                                    current.copy(error = text(R.string.no_longer_out_project, equipment.title))
                                }
                            }
                            else -> {
                                scanFeedback.onScanSuccess()
                                current.copy(scannedItems = current.scannedItems + CheckInItem(equipment), error = null)
                            }
                        }
                    }
                },
                onFailure = { e ->
                    publish {
                        if (bulkRfid) it
                        else {
                            scanFeedback.onScanError()
                            it.copy(error = e.message)
                        }
                    }
                },
            )
        }
    }

    private suspend fun resolve(code: String, rfid: Boolean, work: ScanWork) =
        (if (rfid) scannerRepository.resolveRfid(code, work) else scannerRepository.resolveBarcode(code, work)).orKept(projectRepository, code, rfid, work)

    fun confirmAutoDetectedProject() {
        val project = _uiState.value.autoDetectedProject ?: return
        val first = _uiState.value.autoDetectedEquipment
        publish { it.copy(autoDetectedProject = null, autoDetectedEquipment = null) }
        startReturn(project, first)
    }

    fun dismissAutoDetectedProject() {
        publish { it.copy(autoDetectedProject = null, autoDetectedEquipment = null) }
    }

    fun updateCondition(index: Int, condition: ItemCondition) {
        if (_uiState.value.bookingStarted) return
        publish {
            val items = it.scannedItems.toMutableList()
            if (index in items.indices) items[index] = items[index].copy(condition = condition)
            it.copy(scannedItems = items)
        }
    }

    fun updateNotes(index: Int, notes: String) {
        if (_uiState.value.bookingStarted) return
        publish {
            val items = it.scannedItems.toMutableList()
            if (index in items.indices) items[index] = items[index].copy(notes = notes)
            it.copy(scannedItems = items)
        }
    }

    fun requestPhoto(index: Int) {
        val state = _uiState.value
        if (state.bookingStarted || state.isLoading || state.photoCapture != null || state.sessionId == null) return
        val item = state.scannedItems.getOrNull(index) ?: return
        if (item.photos.size >= 5) return
        publish { it.copy(photoTargetIndex = index, photoCapture = PhotoCapture(state.sessionId, item.equipment.id)) }
    }
    fun onPhotoTaken(capture: PhotoCapture?, uri: Uri?) {
        val state = _uiState.value
        if (capture == null || capture != state.photoCapture || capture.session != state.sessionId || state.bookingStarted) return
        val index = state.scannedItems.indexOfFirst { it.equipment.id == capture.equipment }
        if (index >= 0 && uri != null) addPhoto(index, uri)
        publish { it.copy(photoTargetIndex = -1, photoCapture = null) }
    }

    fun addPhoto(index: Int, uri: Uri) {
        if (_uiState.value.bookingStarted || _uiState.value.isLoading) return
        val compressed = try { recovery.retainPhoto(ImageCompressor.compressPhoto(context, uri) ?: uri) }
        catch (e: Exception) { publish { it.copy(error = text(R.string.photo_could_not_saved, e.message)) }; return }
        publish {
            val items = it.scannedItems.toMutableList()
            if (index in items.indices) {
                val current = items[index]
                if (current.photos.size < 5) {
                    items[index] = current.copy(photos = current.photos + compressed)
                }
            }
            it.copy(scannedItems = items)
        }
    }

    fun removePhoto(itemIndex: Int, photoIndex: Int) {
        if (_uiState.value.bookingStarted) return
        publish {
            val items = it.scannedItems.toMutableList()
            if (itemIndex in items.indices) {
                val current = items[itemIndex]
                if (photoIndex in current.photos.indices) {
                    items[itemIndex] = current.copy(photos = current.photos.toMutableList().apply { removeAt(photoIndex) })
                }
            }
            it.copy(scannedItems = items)
        }
    }

    fun removeItem(index: Int) {
        if (_uiState.value.bookingStarted) return
        publish {
            val items = it.scannedItems.toMutableList()
            if (index in items.indices) items.removeAt(index)
            it.copy(scannedItems = items)
        }
    }

    /** A signature is optional, as for the issue: devices often come back without the customer. */
    fun completeCheckIn(signed: Boolean = false) {
        if (_uiState.value.sessionId == null || _uiState.value.isLoading || _uiState.value.equipmentLoadFailed) return
        // Bereits gebucht: Die gespeicherte Unterschrift gilt, eine zweite wird nicht verlangt.
        if (_uiState.value.bookingStarted) { completeWithSignature(null); return }
        if (_uiState.value.isRfidBulkActive) hardwareScanner.stopRfid()
        publish { it.copy(isRfidBulkActive = false, error = null) }
        if (signed) publish { it.copy(showSignature = true) } else completeWithSignature(null)
    }

    fun updateQuantity(index: Int, quantity: Int) {
        val state = _uiState.value
        val item = state.scannedItems.getOrNull(index) ?: return
        val maximum = state.expectedItems.find { it.equipment.id == item.equipment.id }?.outstanding ?: 0
        if (state.bookingStarted || state.isLoading || quantity !in 1..maximum) return
        publish { it.copy(scannedItems = it.scannedItems.mapIndexed { position, row -> if (position == index) row.copy(quantity = quantity) else row }) }
    }

    fun dismissSignature() {
        publish { it.copy(showSignature = false) }
    }

    fun completeWithSignature(signatureBitmap: android.graphics.Bitmap?) {
        val state = _uiState.value
        if (!state.recoveryReady || state.sessionId == null || state.isLoading || state.equipmentLoadFailed || state.scannedItems.isEmpty()) return
        if (!state.bookingConfirmed && state.scannedItems.any { item -> item.quantity !in 1..(state.expectedItems.find { it.equipment.id == item.equipment.id }?.outstanding ?: 0) }) {
            publish { it.copy(error = text(R.string.quantity_no_longer_open)) }; return
        }
        try { recovery.signature("checkin", state.sessionId, signatureBitmap) }
        catch (e: Exception) { publish { it.copy(error = e.message) }; return }
        publish { it.copy(showSignature = false, isLoading = true, bookingStarted = true, error = null) }
        viewModelScope.launch {
            if (!state.bookingConfirmed) {
                val projectId = state.selectedProject?.id
                if (projectId == null) {
                    publish { it.copy(isLoading = false, error = text(R.string.no_project_selected)) }
                    return@launch
                }
                val currentOwner = runCatching { locationStocks.owner() }.getOrNull()
                if (currentOwner == null || state.locations == null || state.locationOwner != currentOwner) {
                    publish { it.copy(isLoading = false, bookingStarted = false, error = text(R.string.load_target_locations_current_account)) }; return@launch
                }
                val items = state.scannedItems.map { item ->
                    ReturnScanItem(item.equipment, when (item.condition) {
                        ItemCondition.OK -> 5
                        ItemCondition.DAMAGED -> 2
                        ItemCondition.DEFECTIVE -> 1
                    }, item.notes, quantity = item.quantity, disposition = if (item.condition == ItemCondition.OK) "serviceable" else "damaged", locationId = item.locationId, allocationId = item.allocationId)
                }
                try { recovery.freeze("checkin", state.sessionId, state.scannedItems.map { it.equipment.id }) }
                catch (e: Exception) { publish { it.copy(isLoading = false, error = e.message) }; return@launch }
                if (!stillCurrent(state.sessionId)) return@launch
                val booking = scannerRepository.completeCheckin(state.sessionId, projectId, items, state.locationOwner!!.server)
                if (!stillCurrent(state.sessionId)) return@launch
                if (booking.isFailure) {
                    val decided = runCatching { recovery.releasable("checkin") }.getOrDefault(false)
                    publish { it.copy(isLoading = false, error = booking.exceptionOrNull()?.message, canRelease = decided, canPark = false) }
                    return@launch
                }
                if (booking.getOrNull() == BookingOutcome.QUEUED) {
                    val parkable = runCatching { recovery.parkable("checkin") }.getOrDefault(false)
                    publish { it.copy(isLoading = false, canPark = parkable, error = if (parkable) null else text(R.string.saved_offline_return_not_confirmed_yet)) }
                    return@launch
                }
                publish { it.copy(bookingConfirmed = true, canPark = false) }
            }
            retryPhotos()
            try { protocols.finalize("checkin", state.sessionId) }
            catch (e: Exception) { if (stillCurrent(state.sessionId)) publish { it.copy(isLoading = false, error = text(R.string.booking_confirmed_record_open, e.message)) }; return@launch }
            if (!stillCurrent(state.sessionId)) return@launch
            publish { it.copy(protocolConfirmed = true) }
            val refreshed = projectRepository.listProjectEquipment(requireNotNull(state.selectedProject).id)
            if (!stillCurrent(state.sessionId)) return@launch
            if (refreshed.isFailure) {
                publish { it.copy(isLoading = false, error = text(R.string.return_confirmed_remaining_quantities_could_not)) }
                return@launch
            }
            val remaining = refreshed.getOrThrow().filter { it.outstanding > 0 }
            publish { it.copy(expectedItems = remaining, expectedReturnCount = remaining.sumOf { row -> row.outstanding }) }
            publish { it.copy(isLoading = false, showSummary = true) }
        }
    }

    fun dismissSummary() { viewModelScope.launch {
        try { recovery.finish("checkin"); _uiState.value = _uiState.value.copy(completed = true) }
        catch (e: Exception) { publish { it.copy(error = e.message) } }
    } }

    override fun onCleared() {
        hardwareScanner.stopRfid()
        hardwareScanner.closeRfid()
        hardwareScanner.closeBarcodeScan()
        super.onCleared()
    }
}
