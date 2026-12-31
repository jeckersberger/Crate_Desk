package com.rentflow.scanner.ui.checkout

import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.LocationStockRepository
import com.rentflow.scanner.data.repository.MayNotChangeProject
import com.rentflow.scanner.data.repository.ProjectRepository
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.i18n.text
import java.io.IOException

/** Takes a device along that is not planned: it is added to the project first and then issued like any other. */
internal class AdditionalDeviceFlow(
    private val projects: ProjectRepository,
    private val locations: LocationStockRepository,
    private val state: () -> CheckOutUiState,
    private val publish: ((CheckOutUiState) -> CheckOutUiState) -> Unit,
    private val reload: suspend () -> Boolean,
    private val take: (Equipment) -> Unit,
) {
    fun ask(equipment: Equipment) = publish { it.copy(additional = AdditionalDevice(equipment)) }

    /** After a lost answer the server may have added the device, so the list is read again. */
    suspend fun dismiss() {
        val device = state().additional ?: return
        if (device.busy) return
        publish { it.copy(additional = null, error = null) }
        if (device.request != null) reload()
    }

    suspend fun confirm() {
        val device = state().additional ?: return
        val project = state().selectedProject?.id ?: return
        if (device.busy || state().bookingStarted) return
        publish { it.copy(additional = device.copy(busy = true, error = null)) }
        val request = device.request ?: projects.planAdditional(project, device.equipment.id).getOrElse { return failed(device, it) }
        // Saved with the draft before it is sent; a repetition after a restart uses the same operation ID.
        publish { it.copy(additional = device.copy(request = request, busy = true)) }
        val failure = projects.addAdditional(project, request).exceptionOrNull()
        if (state().additional?.equipment?.id != device.equipment.id || state().bookingStarted) return
        when {
            failure == null -> added(device.equipment)
            failure is MayNotChangeProject && unassignedStock(device.equipment.id) -> {
                publish { it.copy(additional = null, error = null).withUnassigned(device.equipment) }
                take(device.equipment)
            }
            // Only a lost answer is repeated unchanged; a refusal is planned anew.
            else -> failed(device.copy(request = request.takeIf { failure is IOException }), failure)
        }
    }

    private suspend fun added(equipment: Equipment) {
        publish { it.copy(additional = null, error = null) }
        if (reload()) take(equipment)
    }

    /** The server issues stock without a location to a project even if it was not planned. */
    private suspend fun unassignedStock(equipmentId: String): Boolean =
        runCatching { locations.selectForIssue(equipmentId).stock.unassigned_available > 0 }.getOrDefault(false)

    private fun failed(device: AdditionalDevice, reason: Throwable) = publish {
        it.copy(additional = device.copy(busy = false, error = if (reason is IOException) text(R.string.additional_needs_connection) else reason.message))
    }
}
