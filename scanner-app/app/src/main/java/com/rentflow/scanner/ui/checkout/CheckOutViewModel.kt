package com.rentflow.scanner.ui.checkout

import android.content.Context
import android.net.Uri
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.hardware.HardwareScanner
import com.rentflow.scanner.data.hardware.ScanFeedback
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.repository.ProjectRepository
import com.rentflow.scanner.data.repository.ScannerRepository
import com.rentflow.scanner.data.repository.BookingOutcome
import com.rentflow.scanner.data.repository.BookingProtocolRepository
import com.rentflow.scanner.data.repository.BookingRecovery
import com.rentflow.scanner.data.repository.LocationStockRepository
import com.rentflow.scanner.data.repository.ReturnPhotoRepository
import com.rentflow.scanner.data.repository.RfidOwner
import com.rentflow.scanner.data.repository.orKept
import com.rentflow.scanner.data.util.ImageCompressor
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.domain.model.EquipmentStatus
import com.rentflow.scanner.domain.model.Project
import com.rentflow.scanner.domain.model.alreadyRead
import com.rentflow.scanner.i18n.text
import com.rentflow.scanner.ui.components.PhotoCapture
import dagger.hilt.android.lifecycle.HiltViewModel
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import com.rentflow.scanner.ui.components.releaseNotice
import java.util.UUID
import javax.inject.Inject

@HiltViewModel
class CheckOutViewModel @Inject constructor(
    @ApplicationContext private val context: Context,
    private val scannerRepository: ScannerRepository,
    private val projectRepository: ProjectRepository,
    private val locationStocks: LocationStockRepository,
    private val hardwareScanner: HardwareScanner,
    private val settingsDataStore: SettingsDataStore,
    private val scanFeedback: ScanFeedback,
    private val recovery: BookingRecovery,
    private val protocols: BookingProtocolRepository,
    photos: ReturnPhotoRepository,
) : ViewModel() {
    private val _uiState = MutableStateFlow(CheckOutUiState())
    val uiState: StateFlow<CheckOutUiState> = _uiState

    private suspend fun stillCurrent(session: String): Boolean {
        if (_uiState.value.sessionId != session) return false
        if (recovery.current("checkout", session)) return true
        _uiState.value = _uiState.value.copy(isLoading = false, recoveryReady = false,
            error = text(R.string.open_saved_booking_again_with_original))
        return false
    }
    private var recoveryOwner: RfidOwner? = null
    private val repeats = com.rentflow.scanner.data.hardware.RfidRepeatFilter()
    private fun publish(transform: (CheckOutUiState) -> CheckOutUiState) {
        val next = transform(_uiState.value)
        try {
            val scope = recoveryOwner
            if (next.sessionId != null && scope != null) recovery.save("checkout", next.sessionId, scope, next)
            _uiState.value = next
        } catch (e: Exception) { _uiState.value = _uiState.value.copy(error = e.message, isLoading = false, recoveryReady = false) }
    }
    fun discardDraft() { if (_uiState.value.isLoading) return; viewModelScope.launch {
        try { recovery.discard("checkout"); _uiState.value = CheckOutUiState(recoveryReady = true); loadProjects() }
        catch (e: Exception) { publish { it.copy(error = e.message) } }
    } }
    /** Ends a booking the server refused; only offered when every position is decided. */
    fun releaseRejected() { if (_uiState.value.isLoading) return; viewModelScope.launch {
        try {
            val booked = recovery.releaseRejected("checkout")
            _uiState.value = CheckOutUiState(recoveryReady = true, notice = releaseNotice(booked)); loadProjects()
        } catch (e: Exception) { publish { it.copy(error = e.message) } }
    } }

    /** The server was not reachable: the booking stays in the queue and the next project can start. */
    fun parkBooking() { if (_uiState.value.isLoading) return; viewModelScope.launch {
        try {
            recovery.park("checkout"); scannerRepository.sendQueued()
            _uiState.value = CheckOutUiState(recoveryReady = true, notice = text(R.string.booking_set_aside)); loadProjects()
        } catch (e: Exception) { publish { it.copy(error = e.message) } }
    } }
    private val additional = AdditionalDeviceFlow(projectRepository, locationStocks, { _uiState.value }, ::publish, ::loadMaterial, ::addOrWarnDefective)
    fun confirmAdditional() { viewModelScope.launch { additional.confirm() } }
    fun dismissAdditional() { viewModelScope.launch { additional.dismiss() } }
    private val issuePhotos = IssuePhotoFlow(photos, { _uiState.value }, ::publish) { recovery.retainPhoto(ImageCompressor.compressPhoto(context, it) ?: it) }
    fun requestPhoto(equipment: Equipment) = issuePhotos.request(equipment)
    fun onPhotoTaken(capture: PhotoCapture?, uri: Uri?) = issuePhotos.taken(capture, uri)
    fun removePhoto(equipment: Equipment, index: Int) = issuePhotos.remove(equipment, index)
    fun retryPhotos() { viewModelScope.launch { issuePhotos.upload() } }
    fun sortPackingList(sort: PackingSort) = publish { it.copy(packingSort = sort) }
    fun showOnlyOpen(only: Boolean) = publish { it.copy(onlyOpen = only) }

    init {
        viewModelScope.launch { issuePhotos.follow() }
        viewModelScope.launch {
            try {
                recoveryOwner = recovery.owner()
                val saved = recovery.restore("checkout")
                if (saved != null) {
                    val restored = recovery.decode(saved, CheckOutUiState::class.java)
                    _uiState.value = restored.copy(isLoading = false, recoveryReady = true, restored = true,
                        bookingStarted = saved.frozenIds.isNotEmpty(), bookingConfirmed = saved.confirmed || restored.bookingConfirmed,
                        completed = false, showSignature = false, error = null, isRfidBulkActive = false, rfidResolving = emptySet(),
                        canRelease = recovery.releasable("checkout"), canPark = recovery.parkable("checkout"), notice = null, photoBusy = false,
                        photoCapture = restored.photoCapture.takeIf { saved.frozenIds.isEmpty() },
                        additional = restored.additional?.copy(busy = false).takeIf { saved.frozenIds.isEmpty() })
                } else _uiState.value = _uiState.value.copy(recoveryReady = true)
            } catch (e: Exception) { _uiState.value = _uiState.value.copy(error = e.message, recoveryReady = false) }
        }

        loadProjects()
        // Init hardware based on scan mode
        viewModelScope.launch {
            val mode = settingsDataStore.scanMode.first()
            hardwareScanner.initBarcodeScan()
            if (mode == SettingsDataStore.SCAN_MODE_RFID) hardwareScanner.prepareRfid()
        }
        // Listen to both — only the active mode will produce events
        viewModelScope.launch {
            hardwareScanner.barcodeScanEvents.collect { event ->
                onBarcodeScanned(event.barcode)
            }
        }
        viewModelScope.launch {
            hardwareScanner.rfidReadEvents.collect { event ->
                if (!repeats.isNew(event.epc)) return@collect
                scanFeedback.onRfidTagFound()
                onRfidTagScanned(event.epc)
            }
        }
    }

    fun loadProjects() {
        viewModelScope.launch {
            publish { it.copy(projectsLoading = true, projectsError = null) }
            projectRepository.listActiveProjects().fold(
                onSuccess = { projects ->
                    val sorted = projects.toProjectsWithUrgency()
                    publish { s -> s.copy(projects = sorted, projectsLoading = false, projectsSavedAt = projectRepository.projectsSavedAt()) }
                },
                onFailure = { e -> publish { it.copy(projectsLoading = false, projectsError = e.message ?: text(R.string.projects_could_not_loaded_2)) } },
            )
        }
    }

    fun toggleShowAll() {
        val current = _uiState.value
        if (!current.showAllJobs) {
            viewModelScope.launch {
                publish { it.copy(isLoading = true, projectsError = null) }
                projectRepository.listProjects().fold(
                    onSuccess = { projects ->
                        val sorted = projects.toProjectsWithUrgency()
                        publish { it.copy(allProjects = sorted, showAllJobs = true, isLoading = false, projectsSavedAt = projectRepository.projectsSavedAt()) }
                    },
                    onFailure = { e -> publish { it.copy(projectsError = e.message ?: text(R.string.projects_could_not_loaded_2), isLoading = false) } },
                )
            }
        } else {
            publish { it.copy(showAllJobs = !it.showAllJobs) }
        }
    }

    fun selectProject(project: Project) {
        if (!_uiState.value.recoveryReady || _uiState.value.isLoading || _uiState.value.bookingStarted) return
        if (_uiState.value.sessionId != null && !_uiState.value.equipmentLoadFailed) {
            publish { it.copy(error = text(R.string.continue_or_discard_saved_draft)) }; return
        }
        val originalSession = _uiState.value.sessionId ?: "local-${UUID.randomUUID()}"
        repeats.reset()
        publish { it.copy(selectedProject = project, isLoading = true, sessionId = originalSession,
            expectedItems = emptyList(), expectedEquipmentIds = emptySet(), issuedItems = emptyList(), shelves = emptyMap(), unassignedOnly = emptySet(),
            listSavedAt = null, additional = null, scannedItems = emptyList(), quantities = emptyMap(), locationSelections = emptyMap(), sources = emptyMap(), photos = emptyMap(), photoCapture = null,
            equipmentLoadFailed = false, error = null, notice = null) }
        loadLocationNames()
        viewModelScope.launch {
            val loaded = projectRepository.listProjectEquipment(project.id)
            if (!stillCurrent(originalSession)) return@launch
            loaded.fold(
                onSuccess = { equipment -> publish { it.withMaterial(equipment, projectRepository.equipmentSavedAt(project.id)) }; loadShelves() },
                onFailure = { error ->
                    publish { it.copy(equipmentLoadFailed = true, isLoading = false, error = error.message) }
                },
            )
            if (loaded.isFailure) return@launch
            scannerRepository.createSession("checkout", project.id).fold(
                onSuccess = { session -> if (!stillCurrent(originalSession)) return@fold; recovery.replaceSession("checkout", originalSession, session.id); publish { it.copy(sessionId = session.id, isLoading = false) } },
                onFailure = {
                    if (!stillCurrent(originalSession)) return@fold
                    publish { it.copy(sessionId = originalSession, isLoading = false) }
                },
            )
        }
    }

    /** Reads the packing list again, for example once the connection is back. Scanned devices stay. */
    fun refreshList() {
        if (_uiState.value.isLoading || _uiState.value.bookingStarted) return
        viewModelScope.launch {
            publish { it.copy(isLoading = true, error = null) }
            loadMaterial()
            publish { it.copy(isLoading = false) }
        }
    }

    private suspend fun loadMaterial(): Boolean {
        val project = _uiState.value.selectedProject ?: return false
        val loaded = projectRepository.listProjectEquipment(project.id)
        if (_uiState.value.selectedProject?.id != project.id || _uiState.value.bookingStarted) return false
        loaded.fold(onSuccess = { rows -> publish { it.withMaterial(rows, projectRepository.equipmentSavedAt(project.id)) }; loadShelves() },
            onFailure = { e -> publish { it.copy(error = e.message) } })
        return loaded.isSuccess
    }

    /** Optional detail: without the stock the packing list shows the location saved with the device. */
    private fun loadShelves() {
        val project = _uiState.value.selectedProject?.id
        val articles = (_uiState.value.expectedItems + _uiState.value.issuedItems).map { it.equipment.id }
        viewModelScope.launch {
            val stocks = runCatching { locationStocks.stocks(articles) }.getOrNull() ?: return@launch
            if (_uiState.value.selectedProject?.id == project) publish { it.copy(shelves = stocks.mapValues { (_, stock) -> stock.shelves() }) }
        }
    }

    fun toggleRfidBulk() {
        if (_uiState.value.sessionId == null || _uiState.value.bookingStarted) return
        val current = _uiState.value.isRfidBulkActive
        if (!current) {
            hardwareScanner.startRfidBulkRead()
        } else {
            hardwareScanner.stopRfid()
        }
        publish { it.copy(isRfidBulkActive = !current) }
    }

    private fun onRfidTagScanned(epc: String) {
        val state = _uiState.value
        if (!state.recoveryReady || state.sessionId == null || state.isLoading || state.equipmentLoadFailed || state.bookingStarted || state.additional != null) return
        if (alreadyRead(epc, true, state.scannedItems, state.onProject) || alreadyRead(epc, false, state.scannedItems, state.onProject)) return
        if (epc in state.rfidResolving) return

        publish { it.copy(rfidResolving = it.rfidResolving + epc) }
        viewModelScope.launch {
            val work = state.scanWork()
            scannerRepository.resolveRfid(epc, work).orKept(projectRepository, epc, rfid = true, work).fold(
                onSuccess = { equipment ->
                    if (_uiState.value.sessionId != state.sessionId || _uiState.value.bookingStarted) return@fold
                    publish { it.copy(rfidResolving = it.rfidResolving - epc) }
                    if (_uiState.value.scannedItems.any { it.id == equipment.id }) return@fold
                    if (equipment.id in state.expectedEquipmentIds) {
                        scanFeedback.onScanSuccess()
                        addOrWarnDefective(equipment)
                    } else if (!state.isRfidBulkActive) {
                        // Bulk reading passes foreign tags on purpose; a single pull tells why nothing was added.
                        scanFeedback.onScanError()
                        publish { it.copy(error = notOnProject(equipment)) }
                        additional.ask(equipment)
                    }
                },
                onFailure = { e ->
                    if (!state.isRfidBulkActive) scanFeedback.onScanError()
                    publish { it.copy(rfidResolving = it.rfidResolving - epc, error = if (state.isRfidBulkActive) it.error else e.message) }
                },
            )
        }
    }

    private fun onBarcodeScanned(barcode: String) {
        val state = _uiState.value
        if (!state.recoveryReady || state.sessionId == null || state.isLoading || state.equipmentLoadFailed || state.bookingStarted || state.additional != null) return
        if (alreadyRead(barcode, false, state.scannedItems, state.onProject)) return

        val work = state.scanWork()
        viewModelScope.launch {
            scannerRepository.resolveBarcode(barcode, work).orKept(projectRepository, barcode, rfid = false, work).fold(
                onSuccess = { equipment ->
                    if (_uiState.value.sessionId != state.sessionId || _uiState.value.bookingStarted) return@fold
                    val isExpected = equipment.id in state.expectedEquipmentIds
                    if (isExpected) {
                        scanFeedback.onScanSuccess()
                        addOrWarnDefective(equipment)
                    } else {
                        scanFeedback.onScanError()
                        publish { it.copy(error = notOnProject(equipment)) }
                        additional.ask(equipment)
                    }
                },
                onFailure = { e ->
                    scanFeedback.onScanError()
                    publish { it.copy(error = e.message) }
                },
            )
        }
    }

    fun confirmDefective() {
        val equipment = _uiState.value.defectiveEquipment ?: return
        publish { it.copy(defectiveEquipment = null) }
        addEquipment(equipment)
    }

    fun dismissDefective() {
        publish { it.copy(defectiveEquipment = null) }
    }

    private fun addOrWarnDefective(equipment: Equipment) {
        if (equipment.status == EquipmentStatus.DAMAGED || equipment.status == EquipmentStatus.IN_MAINTENANCE || equipment.details?.holds.orEmpty().isNotEmpty()) {
            publish { it.copy(defectiveEquipment = equipment) }
        } else {
            addEquipment(equipment)
        }
    }

    fun dismissSummary() { viewModelScope.launch {
        try { recovery.finish("checkout"); _uiState.value = _uiState.value.copy(completed = true) }
        catch (e: Exception) { publish { it.copy(error = e.message) } }
    } }

    private fun addEquipment(equipment: Equipment) {
        val state = _uiState.value
        if (state.sessionId == null || state.bookingStarted || state.isLoading) return
        if (equipment.id !in state.expectedEquipmentIds) {
            publish { it.copy(error = notOnProject(equipment)) }
            return
        }
        publish { if (it.scannedItems.any { item -> item.id == equipment.id }) it else
            it.copy(scannedItems = it.scannedItems + equipment, quantities = it.quantities + (equipment.id to 1), error = null) }
        loadLocations(equipment.id)
    }

    private fun notOnProject(equipment: Equipment) =
        text(R.string.not_open_in_project_assign_it, equipment.title)

    /** Optional detail: without the names the packing list simply shows no shelf. */
    private fun loadLocationNames() {
        if (_uiState.value.locationNames.isNotEmpty()) return
        viewModelScope.launch {
            val names = runCatching { locationStocks.catalogOrKept() }.getOrNull()?.associate { it.id to it.code } ?: return@launch
            publish { it.copy(locationNames = names) }
        }
    }

    fun loadLocations(equipmentId: String) {
        if (_uiState.value.bookingStarted) return
        val session = _uiState.value.sessionId
        viewModelScope.launch {
            try {
                val selection = locationStocks.selectForIssue(equipmentId)
                if (_uiState.value.sessionId != session || _uiState.value.bookingStarted) return@launch
                publish { current ->
                    val next = current.copy(locationSelections = current.locationSelections + (equipmentId to selection), sources = current.sources - equipmentId)
                    // With a single source there is nothing to choose.
                    val choices = next.issueSources(equipmentId)
                    if (choices.size == 1) next.copy(sources = next.sources + (equipmentId to choices.single())) else next
                }
            } catch (e: Exception) { publish { it.copy(error = e.message) } }
        }
    }
    fun selectSource(equipmentId: String, locationId: String?) {
        if (_uiState.value.bookingStarted || _uiState.value.isLoading) return
        val stock = _uiState.value.locationSelections[equipmentId]?.stock ?: return
        if (stock.quantity(locationId, "available") <= 0 || locationId !in _uiState.value.issueSources(equipmentId)) return
        publish { it.copy(sources = it.sources + (equipmentId to locationId)) }
    }

    fun updateQuantity(equipmentId: String, quantity: Int) {
        val state = _uiState.value
        val maximum = state.expectedItems.find { it.equipment.id == equipmentId }?.unissued ?: 0
        if (state.bookingStarted || state.isLoading || quantity !in 1..maximum) return
        publish { it.copy(quantities = it.quantities + (equipmentId to quantity)) }
    }

    fun removeItem(equipment: Equipment) {
        if (_uiState.value.bookingStarted) return
        publish { it.copy(scannedItems = it.scannedItems - equipment, quantities = it.quantities - equipment.id, photos = it.photos - equipment.id) }
    }

    fun completeCheckOutDirect() {
        val state = _uiState.value
        if (!state.bookingStarted && state.sessionId != null) {
            try { recovery.signature("checkout", state.sessionId, null) }
            catch (e: Exception) { publish { it.copy(error = e.message) }; return }
        }
        completeCheckOut()
    }

    fun requestSignature() {
        val state = _uiState.value
        if (state.bookingStarted || state.isLoading) return
        if (state.scannedItems.any { !state.sources.containsKey(it.id) }) {
            publish { it.copy(error = text(R.string.choose_every_item_which_location_it)) }; return
        }
        publish { it.copy(showSignature = true) }
    }

    fun dismissSignature() {
        publish { it.copy(showSignature = false) }
    }

    fun completeWithSignature(signatureBitmap: android.graphics.Bitmap?) {
        val state = _uiState.value
        if (!state.recoveryReady || state.sessionId == null || state.isLoading || state.bookingStarted) return
        try { recovery.signature("checkout", state.sessionId, signatureBitmap) }
        catch (e: Exception) { publish { it.copy(error = e.message) }; return }
        publish { it.copy(showSignature = false) }
        completeCheckOut()
    }

    private fun completeCheckOut() {
        val state = _uiState.value
        if (!state.recoveryReady || state.sessionId == null || state.isLoading || state.equipmentLoadFailed || state.scannedItems.isEmpty()) return
        if (!state.bookingConfirmed && state.scannedItems.any { item -> (state.quantities[item.id] ?: 1) !in 1..(state.expectedItems.find { it.equipment.id == item.id }?.unissued ?: 0) }) {
            publish { it.copy(error = text(R.string.quantity_no_longer_open)) }; return
        }
        publish { it.copy(bookingStarted = true, isLoading = true) }
        viewModelScope.launch {
            publish { it.copy(isLoading = true, error = null) }
            if (state.isRfidBulkActive) {
                hardwareScanner.stopRfid()
                publish { it.copy(isRfidBulkActive = false) }
            }
            if (!state.bookingConfirmed) {
                val projectId = state.selectedProject?.id
                if (projectId == null) {
                    publish { it.copy(isLoading = false, error = text(R.string.no_project_selected)) }
                    return@launch
                }
                if (state.scannedItems.any { !state.sources.containsKey(it.id) }) {
                    publish { it.copy(isLoading = false, bookingStarted = false, error = text(R.string.choose_every_item_which_location_it)) }; return@launch
                }
                val currentOwner = runCatching { locationStocks.owner() }.getOrNull()
                if (currentOwner == null || state.locationSelections.values.any { it.owner != currentOwner }) {
                    publish { it.copy(isLoading = false, bookingStarted = false, error = text(R.string.account_or_server_changed_reload_stock)) }; return@launch
                }
                try { recovery.freeze("checkout", state.sessionId, state.scannedItems.map { it.id }) }
                catch (e: Exception) { publish { it.copy(isLoading = false, error = e.message) }; return@launch }
                if (!stillCurrent(state.sessionId)) return@launch
                val booking = scannerRepository.completeCheckout(state.sessionId, projectId, state.scannedItems, state.quantities, state.sources, state.locationSelections.values.first().owner.server)
                if (!stillCurrent(state.sessionId)) return@launch
                if (booking.isFailure) {
                    val decided = runCatching { recovery.releasable("checkout") }.getOrDefault(false)
                    publish { it.copy(isLoading = false, error = booking.exceptionOrNull()?.message, canRelease = decided, canPark = false) }
                    return@launch
                }
                if (booking.getOrNull() == BookingOutcome.QUEUED) {
                    val parkable = runCatching { recovery.parkable("checkout") }.getOrDefault(false)
                    publish { it.copy(isLoading = false, canPark = parkable, error = if (parkable) null else text(R.string.saved_offline_issue_not_confirmed_yet)) }
                    return@launch
                }
                publish { it.copy(bookingConfirmed = true, canPark = false) }
            }
            retryPhotos()
            try { protocols.finalize("checkout", state.sessionId) }
            catch (e: Exception) { if (stillCurrent(state.sessionId)) publish { it.copy(isLoading = false, error = text(R.string.booking_confirmed_record_open, e.message)) }; return@launch }
            if (!stillCurrent(state.sessionId)) return@launch
            publish { it.copy(protocolConfirmed = true) }
            val projectId = requireNotNull(state.selectedProject).id
            val refreshed = projectRepository.listProjectEquipment(projectId)
            if (!stillCurrent(state.sessionId)) return@launch
            if (refreshed.isFailure) {
                publish { it.copy(isLoading = false, error = text(R.string.issue_confirmed_remaining_quantities_could_not)) }
                return@launch
            }
            publish { it.copy(unassignedOnly = emptySet()).withMaterial(refreshed.getOrThrow(), projectRepository.equipmentSavedAt(projectId)) }
            publish { it.copy(isLoading = false, showSummary = true) }
        }
    }

    override fun onCleared() {
        super.onCleared()
        hardwareScanner.closeBarcodeScan()
        hardwareScanner.closeRfid()
    }
}
