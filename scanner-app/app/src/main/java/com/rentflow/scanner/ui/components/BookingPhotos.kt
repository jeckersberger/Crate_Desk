package com.rentflow.scanner.ui.components

import android.Manifest
import android.content.ActivityNotFoundException
import android.content.pm.PackageManager
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CameraAlt
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.core.content.FileProvider
import coil.compose.AsyncImage
import com.rentflow.scanner.R
import java.io.File
import java.util.UUID

/** The server accepts no more per booked position. */
const val MAX_PHOTOS = 5

/** A picture that is being taken; the token keeps a late camera answer away from another device. */
data class PhotoCapture(val session: String, val equipment: String, val token: String = UUID.randomUUID().toString())

/** Opens the camera for every new [capture]; the answer also arrives after the app was closed meanwhile. */
@Composable
fun PhotoCamera(capture: PhotoCapture?, onTaken: (PhotoCapture?, Uri?) -> Unit) {
    val context = LocalContext.current
    var target by rememberSaveable { mutableStateOf<String?>(null) }
    var session by rememberSaveable { mutableStateOf<String?>(null) }
    var equipment by rememberSaveable { mutableStateOf<String?>(null) }
    var token by rememberSaveable { mutableStateOf<String?>(null) }
    var problem by rememberSaveable { mutableStateOf<Int?>(null) }
    fun finish(success: Boolean) {
        val taken = token?.let { PhotoCapture(session.orEmpty(), equipment.orEmpty(), it) }
        onTaken(taken, if (success) target?.let(Uri::parse) else null)
        token = null; target = null
    }
    val camera = rememberLauncherForActivityResult(ActivityResultContracts.TakePicture(), ::finish)
    fun open() {
        try { target?.let { camera.launch(Uri.parse(it)) } }
        catch (_: ActivityNotFoundException) { problem = R.string.photo_no_camera; finish(false) }
    }
    // The app also reads QR codes. Because of that Android demands the permission for the camera app as well.
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) open() else { problem = R.string.photo_camera_forbidden; finish(false) }
    }
    LaunchedEffect(capture?.token) {
        if (capture != null && token != capture.token) {
            val directory = File(context.filesDir, "booking_photos").apply { mkdirs() }
            val uri = FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", File(directory, "capture_${capture.token}.jpg"))
            target = uri.toString(); session = capture.session; equipment = capture.equipment; token = capture.token
            if (ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) open()
            else permission.launch(Manifest.permission.CAMERA)
        }
    }
    problem?.let {
        AlertDialog(onDismissRequest = { problem = null }, title = { Text(stringResource(R.string.photo_not_possible)) }, text = { Text(stringResource(it)) },
            confirmButton = { Button(onClick = { problem = null }) { Text(stringResource(R.string.close)) } })
    }
}

/** The pictures of one device with a button for the next one. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun PhotoRow(photos: List<Uri>, enabled: Boolean, onAdd: () -> Unit, onRemove: (Int) -> Unit) {
    FlowRow(verticalArrangement = Arrangement.spacedBy(8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        photos.forEachIndexed { index, uri ->
            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                AsyncImage(
                    model = uri,
                    contentDescription = stringResource(R.string.photo_number, index + 1),
                    modifier = Modifier.size(72.dp).clip(RoundedCornerShape(8.dp))
                        .border(1.dp, MaterialTheme.colorScheme.primary, RoundedCornerShape(8.dp)),
                    contentScale = ContentScale.Crop,
                )
                // Below the picture and full size, so that gloves do not hit it by accident.
                IconButton(onClick = { onRemove(index) }, enabled = enabled) {
                    Icon(Icons.Default.Delete, contentDescription = stringResource(R.string.remove), tint = MaterialTheme.colorScheme.error)
                }
            }
        }
        if (photos.size < MAX_PHOTOS) OutlinedButton(onClick = onAdd, enabled = enabled, modifier = Modifier.heightIn(min = 56.dp)) {
            Icon(Icons.Default.CameraAlt, contentDescription = null, modifier = Modifier.size(18.dp))
            Spacer(Modifier.width(6.dp))
            Text(stringResource(R.string.checkin_add_photo))
        } else Text(stringResource(R.string.checkin_max_photos), style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}
