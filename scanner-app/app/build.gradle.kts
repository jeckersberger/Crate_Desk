import java.util.Properties

// The release key never lives in this repository: local.properties or environment variables name it.
val localProperties = Properties().apply {
    rootProject.file("local.properties").takeIf { it.exists() }?.inputStream()?.use { load(it) }
}
fun releaseSetting(name: String): String? =
    (localProperties.getProperty(name) ?: System.getenv(name))?.takeIf { it.isNotBlank() }
val releaseSettings = listOf("RELEASE_STORE_FILE", "RELEASE_STORE_PASSWORD", "RELEASE_KEY_ALIAS", "RELEASE_KEY_PASSWORD")
val missingReleaseSettings = releaseSettings.filter { releaseSetting(it) == null }

// VERSION is the only place for the version number; 1.2.3 becomes version code 110203. Test versions before
// the first release used codes up to 20500, and Android only installs higher ones.
val appVersion = rootProject.file("VERSION").readText().trim()
val appVersionCode = Regex("""(\d{1,4})\.(\d{1,2})\.(\d{1,2})""").matchEntire(appVersion)?.destructured
    ?.let { (major, minor, patch) -> 100_000 + major.toInt() * 10_000 + minor.toInt() * 100 + patch.toInt() }
    ?: throw GradleException("VERSION muss drei Zahlen wie 1.0.0 enthalten: $appVersion")

// Every values-xx folder with texts is a language of the app; the unqualified folder is German.
val appLanguages = listOf("de") + file("src/main/res").listFiles().orEmpty()
    .filter { it.name.startsWith("values-") && it.listFiles().orEmpty().any { file -> file.name.startsWith("strings") } }
    .map { it.name.removePrefix("values-").replace("-r", "-") }.sorted()

// The RFID driver belongs to the manufacturer of the device and is not part of the repository (see README.md).
val rfidDriver = file("libs/rfiddrive-release.aar")

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.android)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.hilt)
    alias(libs.plugins.ksp)
}

android {
    namespace = "com.rentflow.scanner"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.rentflow.scanner"
        minSdk = 28
        targetSdk = 35
        versionCode = appVersionCode
        versionName = appVersion
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        buildConfigField("String", "APP_LANGUAGES", "\"${appLanguages.joinToString(",")}\"")
    }

    // Without the driver the app still builds and scans barcodes, only RFID reports a missing reader.
    if (!rfidDriver.isFile) sourceSets["main"].java.srcDir("src/placeholder/java")

    signingConfigs {
        if (missingReleaseSettings.isEmpty()) create("release") {
            storeFile = rootProject.file(releaseSetting("RELEASE_STORE_FILE")!!)
            storePassword = releaseSetting("RELEASE_STORE_PASSWORD")
            keyAlias = releaseSetting("RELEASE_KEY_ALIAS")
            keyPassword = releaseSetting("RELEASE_KEY_PASSWORD")
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            signingConfig = signingConfigs.findByName("release")
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro"
            )
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions {
        jvmTarget = "17"
    }
    buildFeatures {
        compose = true
        buildConfig = true
    }
    // All languages stay in the package, otherwise the setting would have nothing to switch to.
    bundle { language { enableSplit = false } }
    androidResources {
        generateLocaleConfig = true
    }
    lint {
        // A missing or broken translation must never reach the device.
        error += setOf("MissingTranslation", "ExtraTranslation", "HardcodedText", "StringFormatMatches",
            "StringFormatInvalid", "StringFormatCount", "MissingQuantity", "ImpliedQuantity")
        abortOnError = true
    }
}

// Without a key Gradle would silently build an unsigned file that no device installs.
val requireReleaseKey by tasks.registering {
    val missing = missingReleaseSettings
    val keyFile = releaseSetting("RELEASE_STORE_FILE")?.let { rootProject.file(it) }
    val driver = rfidDriver
    doLast {
        if (!driver.isFile) throw GradleException("RFID-Treiber fehlt: $driver (siehe README.md). Ohne ihn liest die App keine RFID-Etiketten.")
        if (missing.isNotEmpty()) throw GradleException("Release-Schlüssel fehlt: ${missing.joinToString()} in local.properties oder als Umgebungsvariable setzen (siehe README.md).")
        if (keyFile?.isFile != true) throw GradleException("Schlüsseldatei aus RELEASE_STORE_FILE nicht gefunden: $keyFile")
    }
}
tasks.matching { it.name == "preReleaseBuild" }.configureEach { dependsOn(requireReleaseKey) }

dependencies {
    // CF-H906 Hardware SDK (barcode scanner + UHF RFID); the AAR already bundles platform_sdk
    if (rfidDriver.isFile) implementation(files(rfidDriver))

    // Core
    implementation("androidx.appcompat:appcompat:1.7.0")
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.lifecycle.runtime.ktx)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(libs.androidx.activity.compose)

    // Compose
    implementation(platform(libs.androidx.compose.bom))
    implementation(libs.androidx.compose.ui)
    implementation(libs.androidx.compose.ui.graphics)
    implementation(libs.androidx.compose.ui.tooling.preview)
    implementation(libs.androidx.compose.material3)
    implementation(libs.androidx.compose.material.icons)
    implementation(libs.androidx.navigation.compose)
    debugImplementation(libs.androidx.compose.ui.tooling)

    // Hilt
    implementation(libs.hilt.android)
    ksp(libs.hilt.compiler)
    implementation(libs.hilt.navigation.compose)
    implementation(libs.hilt.work)
    ksp(libs.hilt.work.compiler)

    // Network
    implementation(libs.retrofit)
    implementation(libs.retrofit.gson)
    implementation(libs.okhttp)
    implementation(libs.okhttp.logging)

    // Database
    implementation(libs.room.runtime)
    implementation(libs.room.ktx)
    ksp(libs.room.compiler)

    // Preferences
    implementation(libs.datastore.preferences)
    implementation(libs.security.crypto)

    // Background
    implementation(libs.workmanager)

    // Camera
    implementation(libs.camerax.core)
    implementation(libs.camerax.camera2)
    implementation(libs.camerax.lifecycle)
    implementation(libs.camerax.view)
    implementation(libs.mlkit.barcode)

    // Image Loading
    implementation(libs.coil.compose)

    // Testing
    testImplementation(libs.junit)
    testImplementation(libs.mockk)
    testImplementation(libs.coroutines.test)
    androidTestImplementation(libs.androidx.junit)
    androidTestImplementation(libs.androidx.espresso.core)
}
