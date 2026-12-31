package com.rentflow.scanner.integration

import android.os.Bundle
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.rentflow.scanner.data.api.ServerConnectionProbe
import com.rentflow.scanner.data.preferences.SettingsDataStore
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith

/** Explicitly invoked configuration helper; never accesses credentials or Room. */
@RunWith(AndroidJUnit4::class)
class ServerConnectionSetupTest {
    @Test
    fun verifiesAndSavesServerAddress() = runBlocking {
        val args = InstrumentationRegistry.getArguments()
        assumeTrue("Server configuration requires explicit opt-in", args.getString("configureServerConnection") == "true")
        val url = args.getString("serverUrl")?.trim()
            ?: throw AssertionError("serverUrl argument is required")
        val tenantSlug = args.getString("tenantSlug")?.trim()
        if (tenantSlug != null) {
            assertTrue("tenantSlug must not be blank when provided", tenantSlug.isNotBlank())
        }
        val verified = withContext(Dispatchers.IO) { ServerConnectionProbe().check(url) }
        assertTrue("Server did not return the expected auth setup contract; settings unchanged", verified)

        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val settings = SettingsDataStore(instrumentation.targetContext)
        settings.setServerUrl(url)
        assertTrue("Verified server address was not persisted", settings.serverUrl.first() == url)
        if (tenantSlug != null) {
            settings.setTenantSlug(tenantSlug)
            assertTrue("Company identifier was not persisted", settings.tenantSlug.first() == tenantSlug)
        }
        instrumentation.sendStatus(0, Bundle().apply {
            putString("server_connection_setup", "verified_and_saved")
        })
    }
}
