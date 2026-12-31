package com.rentflow.scanner

import android.app.Application
import android.content.Context
import androidx.hilt.work.HiltWorkerFactory
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.i18n.Texts
import com.rentflow.scanner.ui.theme.Appearance
import dagger.hilt.android.HiltAndroidApp
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import javax.inject.Inject

@HiltAndroidApp
class RentFlowScannerApp : Application(), androidx.work.Configuration.Provider {
    @Inject lateinit var workerFactory: HiltWorkerFactory
    @Inject lateinit var settings: SettingsDataStore

    /** Before the first screen opens, otherwise it would flash up in the wrong brightness. */
    override fun onCreate() {
        super.onCreate()
        Appearance.of(runBlocking { settings.appearance.first() }).apply()
    }

    override val workManagerConfiguration: androidx.work.Configuration
        get() = androidx.work.Configuration.Builder()
            .setWorkerFactory(workerFactory)
            .build()

    override fun attachBaseContext(base: Context) {
        super.attachBaseContext(base)
        Texts.install(this)
    }
}
