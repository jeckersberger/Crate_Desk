package com.rentflow.scanner.integration

import android.os.Bundle
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.google.gson.Gson
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.preferences.QueueOwner
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith
import retrofit2.Retrofit
import retrofit2.converter.gson.GsonConverterFactory
import java.io.File
import java.util.UUID

@RunWith(AndroidJUnit4::class)
class RfidWireIntegrationTest {
    private data class Fixture(val token: String, val tenantId: String, val actorId: String,
        val equipmentId: String, val baseUrl: String, val scannerBaseUrl: String, val EPC: String)

    @Test fun bindsResolvesReplaysAndUnbindsIsolatedEquipment() = runBlocking {
        val args = InstrumentationRegistry.getArguments()
        assumeTrue("RFID wire test requires explicit opt-in", args.getString("rfidWire") == "true")
        try {
            val path = args.getString("rfidConfigFile") ?: error("fixture missing")
            val file = File(path).canonicalFile
            require(file.path.startsWith("/data/local/tmp/") || file.path.startsWith(InstrumentationRegistry.getInstrumentation().targetContext.cacheDir.canonicalPath + "/"))
            val fixture = Gson().fromJson(file.readText(), Fixture::class.java)
            val owner = QueueOwner(fixture.tenantId, fixture.actorId)
            val epc = canonicalEpc(fixture.EPC)
            val client = OkHttpClient.Builder().followRedirects(false).followSslRedirects(false)
                .addInterceptor { chain -> chain.proceed(chain.request().newBuilder().header("Authorization", "Bearer ${fixture.token}").build()) }.build()
            fun retrofit(url: String) = Retrofit.Builder().baseUrl(url.trimEnd('/') + "/").client(client)
                .addConverterFactory(GsonConverterFactory.create()).build()
            val api = retrofit(fixture.baseUrl).create(RfidApi::class.java)
            val scanner = retrofit(fixture.scannerBaseUrl).create(ScannerApi::class.java)
            val server = RfidServer(fixture.baseUrl.trimEnd('/'))
            suspend fun snapshot(): RfidSnapshot {
                val response = api.snapshot(fixture.equipmentId, owner, server)
                check(response.isSuccessful)
                return response.body()?.data ?: error("snapshot missing")
            }
            val initial = snapshot()
            check(initial.equipment_id == fixture.equipmentId && initial.rfid_tag == null)
            val command = RfidCommand(UUID.randomUUID().toString(), "bind", initial.rfid_revision, "Isolated Android wire test", epc)
            val result = api.command(fixture.equipmentId, command, owner, server)
            check(result.isSuccessful)
            val receipt = result.body()?.data ?: error("receipt missing")
            receipt.validate(command, initial, owner)
            check(snapshot() == receipt.after)
            val resolved = scanner.resolveBarcode(epc, owner, "rfid")
            check(resolved.isSuccessful && resolved.body()?.data?.found == true)
            check(resolved.body()?.data?.equipment?.id == fixture.equipmentId && resolved.body()?.data?.equipment?.rfid_tag == epc)
            val replay = api.command(fixture.equipmentId, command, owner, server)
            check(replay.isSuccessful && replay.body()?.data == receipt && snapshot() == receipt.after)
            val unbind = RfidCommand(UUID.randomUUID().toString(), "unbind", receipt.after.rfid_revision, "Isolated Android fixture cleanup")
            val removed = api.command(fixture.equipmentId, unbind, owner, server)
            check(removed.isSuccessful)
            val removeReceipt = removed.body()?.data ?: error("unbind missing")
            removeReceipt.validate(unbind, receipt.after, owner)
            check(snapshot() == removeReceipt.after && removeReceipt.after.rfid_tag == null)
            val oldReplay = api.command(fixture.equipmentId, command, owner, server)
            check(oldReplay.isSuccessful && oldReplay.body()?.data == receipt)
            check(snapshot() == removeReceipt.after)
            InstrumentationRegistry.getInstrumentation().sendStatus(0, Bundle().apply {
                putString("rfid_wire", "bind_resolve_replay_unbind_verified")
            })
        } catch (_: Exception) {
            throw AssertionError("Isolated RFID wire verification failed; fixture values suppressed")
        }
    }
}
