package com.rentflow.scanner.data.api

import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.di.AppModule
import io.mockk.mockk
import okhttp3.logging.HttpLoggingInterceptor
import org.junit.Assert.assertFalse
import org.junit.Test

class NetworkLoggingTest {
    @Test fun shippingClientHasNoHttpLoggingInDebugOrRelease() {
        val client = AppModule.provideOkHttpClient(
            mockk<DynamicBaseUrlInterceptor>(), mockk<AuthInterceptor>(),
            mockk<TokenManager>(), mockk<SettingsDataStore>(),
        )
        assertFalse((client.interceptors + client.networkInterceptors).any { it is HttpLoggingInterceptor })
    }
}
