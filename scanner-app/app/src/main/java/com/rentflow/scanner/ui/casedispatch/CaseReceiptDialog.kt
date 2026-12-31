package com.rentflow.scanner.ui.casedispatch

import androidx.compose.ui.res.stringResource
import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text
import com.rentflow.scanner.ui.components.displayMoment
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.data.api.CaseDispatchReceipt

@Composable internal fun CaseReceiptDialog(receipt: CaseDispatchReceipt, close: () -> Unit) {
    val dispatch = requireNotNull(receipt.dispatch)
    AlertDialog(onDismissRequest = close, title = { Text(stringResource(R.string.confirmed_flightcase_receipt)) }, text = {
        Column(Modifier.heightIn(max = 460.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(dispatch.snapshot.`case`.name); Text(actionText(receipt.action)); Text(displayMoment(receipt.accepted_at))
            Text(stringResource(R.string.flightcase_state, caseStatus(dispatch.status), if (dispatch.container_returned) text(R.string.case_returned) else text(R.string.not_back_yet)))
            dispatch.lines.forEach { line ->
                Text(stringResource(R.string.planned_issued_usable_damaged_returned_still, dispatch.snapshot.items.single { it.equipment_id == line.equipment_id }.name, line.quantity, line.checked_out, line.returned, line.returned_damaged, line.outstanding))
            }
            receipt.movements.forEach { m -> Text(stringResource(R.string.available_blocked, dispatch.snapshot.items.single { it.equipment_id == m.equipment_id }.name, m.before.quantity_available, m.after.quantity_available, m.before.quantity_blocked, m.after.quantity_blocked)) }
            dispatch.check?.decisions?.filter { it.severity != "none" }?.forEach { Text(decisionText(it)) }
            if (dispatch.notes.isNotBlank()) Text(dispatch.notes)
        }
    }, confirmButton = { TextButton(onClick = close) { Text(stringResource(R.string.close)) } })
}
