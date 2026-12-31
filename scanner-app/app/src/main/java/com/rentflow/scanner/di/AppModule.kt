package com.rentflow.scanner.di

import android.content.Context
import androidx.room.Room
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.db.ScannerDatabase
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.preferences.TokenManager
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import okhttp3.OkHttpClient
import retrofit2.Retrofit
import retrofit2.converter.gson.GsonConverterFactory
import java.util.concurrent.TimeUnit
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
object AppModule {

    private const val PLACEHOLDER_BASE_URL = "http://localhost/"

    @Provides
    @Singleton
    fun provideDynamicBaseUrlInterceptor(settingsDataStore: SettingsDataStore): DynamicBaseUrlInterceptor {
        return DynamicBaseUrlInterceptor(settingsDataStore)
    }

    @Provides
    @Singleton
    fun provideOkHttpClient(
        dynamicBaseUrlInterceptor: DynamicBaseUrlInterceptor,
        authInterceptor: AuthInterceptor,
        tokenManager: TokenManager,
        settingsDataStore: SettingsDataStore,
    ): OkHttpClient {
        return OkHttpClient.Builder()
            .addInterceptor(dynamicBaseUrlInterceptor)
            .addInterceptor(authInterceptor)
            .addInterceptor(ConnectionErrorInterceptor())
            .authenticator(TokenAuthenticator(tokenManager, settingsDataStore))
            // The API never redirects; following one could move credentials to another host or to http.
            .followRedirects(false)
            .followSslRedirects(false)
            .connectTimeout(15, TimeUnit.SECONDS)
            .readTimeout(15, TimeUnit.SECONDS)
            .build()
    }

    @Provides
    @Singleton
    fun provideRetrofit(client: OkHttpClient): Retrofit {
        return Retrofit.Builder()
            .baseUrl(PLACEHOLDER_BASE_URL)
            .client(client)
            .addConverterFactory(GsonConverterFactory.create())
            .build()
    }

    @Provides
    @Singleton
    fun provideAuthApi(retrofit: Retrofit): AuthApi = retrofit.create(AuthApi::class.java)

    @Provides
    @Singleton
    fun provideScannerApi(retrofit: Retrofit): ScannerApi = retrofit.create(ScannerApi::class.java)

    @Provides
    @Singleton
    fun provideDeviceChecksApi(retrofit: Retrofit): DeviceChecksApi = retrofit.create(DeviceChecksApi::class.java)

    @Provides
    @Singleton
    fun provideConditionApi(retrofit: Retrofit): ConditionApi = retrofit.create(ConditionApi::class.java)

    @Provides
    @Singleton
    fun provideMyDayApi(retrofit: Retrofit): MyDayApi = retrofit.create(MyDayApi::class.java)

    @Provides
    @Singleton
    fun provideRfidApi(retrofit: Retrofit): RfidApi = retrofit.create(RfidApi::class.java)

    @Provides
    @Singleton
    fun provideLocationStockApi(client: OkHttpClient): LocationStockApi = Retrofit.Builder()
        .baseUrl(PLACEHOLDER_BASE_URL).client(client.newBuilder().followRedirects(false).followSslRedirects(false).build())
        .addConverterFactory(GsonConverterFactory.create(com.google.gson.GsonBuilder().serializeNulls().create()))
        .build().create(LocationStockApi::class.java)

    @Provides
    @Singleton
    fun provideStockCountApi(client: OkHttpClient): StockCountApi = Retrofit.Builder()
        .baseUrl(PLACEHOLDER_BASE_URL).client(client.newBuilder().followRedirects(false).followSslRedirects(false).build())
        .addConverterFactory(GsonConverterFactory.create(com.google.gson.GsonBuilder().serializeNulls().create()))
        .build().create(StockCountApi::class.java)

    @Provides
    @Singleton
    fun provideStockTransferApi(client: OkHttpClient): StockTransferApi = Retrofit.Builder()
        .baseUrl(PLACEHOLDER_BASE_URL).client(client.newBuilder().followRedirects(false).followSslRedirects(false).build())
        .addConverterFactory(GsonConverterFactory.create(com.google.gson.GsonBuilder().serializeNulls().create()))
        .build().create(StockTransferApi::class.java)

    @Provides
    @Singleton
    fun provideBookingProtocolApi(client: OkHttpClient): BookingProtocolApi = Retrofit.Builder()
        .baseUrl(PLACEHOLDER_BASE_URL).client(client.newBuilder().followRedirects(false).followSslRedirects(false).build())
        .addConverterFactory(GsonConverterFactory.create()).build().create(BookingProtocolApi::class.java)

    @Provides
    @Singleton
    fun provideReturnPhotoApi(client: OkHttpClient): ReturnPhotoApi = Retrofit.Builder()
        .baseUrl(PLACEHOLDER_BASE_URL).client(client.newBuilder().followRedirects(false).followSslRedirects(false).build())
        .addConverterFactory(GsonConverterFactory.create()).build().create(ReturnPhotoApi::class.java)

    @Provides
    @Singleton
    fun provideWarehouseBookingApi(client: OkHttpClient): WarehouseBookingApi = Retrofit.Builder()
        .baseUrl(PLACEHOLDER_BASE_URL).client(client.newBuilder().followRedirects(false).followSslRedirects(false).build())
        .addConverterFactory(GsonConverterFactory.create(com.google.gson.GsonBuilder().serializeNulls().create()))
        .build().create(WarehouseBookingApi::class.java)

    @Provides
    @Singleton
    fun provideCaseDispatchApi(client: OkHttpClient): CaseDispatchApi = Retrofit.Builder()
        .baseUrl(PLACEHOLDER_BASE_URL).client(client.newBuilder().followRedirects(false).followSslRedirects(false).build())
        .addConverterFactory(GsonConverterFactory.create(com.google.gson.GsonBuilder().serializeNulls().create()))
        .build().create(CaseDispatchApi::class.java)

    @Provides
    @Singleton
    fun provideFlightcaseApi(client: OkHttpClient): FlightcaseApi = Retrofit.Builder()
        .baseUrl(PLACEHOLDER_BASE_URL).client(client.newBuilder().followRedirects(false).followSslRedirects(false).build())
        .addConverterFactory(GsonConverterFactory.create(com.google.gson.GsonBuilder().serializeNulls().create()))
        .build().create(FlightcaseApi::class.java)

    @Provides
    @Singleton
    fun provideProjectApi(retrofit: Retrofit): ProjectApi = retrofit.create(ProjectApi::class.java)

    @Provides
    @Singleton
    fun provideDatabase(@ApplicationContext context: Context): ScannerDatabase {
        return Room.databaseBuilder(context, ScannerDatabase::class.java, "scanner_db")
            .addMigrations(ScannerDatabase.MIGRATION_1_2, ScannerDatabase.MIGRATION_2_3, ScannerDatabase.MIGRATION_3_4,
                ScannerDatabase.MIGRATION_4_5)
            .build()
    }

    @Provides
    fun providePendingScanDao(db: ScannerDatabase) = db.pendingScanDao()

    @Provides
    fun provideCachedAnswerDao(db: ScannerDatabase) = db.cachedAnswerDao()

    @Provides
    @Singleton
    fun provideOfflineStore(cache: com.rentflow.scanner.data.repository.OfflineCache): com.rentflow.scanner.data.repository.OfflineStore = cache
}
