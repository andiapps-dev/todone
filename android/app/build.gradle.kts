plugins {
    id("com.android.application")
}

android {
    namespace = "com.andiapps.todonevoice"
    compileSdk = 37

    defaultConfig {
        // The watch app uses the SAME applicationId on purpose: the Data Layer only
        // delivers between apps with the same package (see health-tracker's wear
        // module for the story).
        applicationId = "com.andiapps.todonevoice"
        minSdk = 26
        targetSdk = 37
        versionCode = 29
        versionName = "1.11.0"
    }

    buildTypes {
        debug { isMinifyEnabled = false }
        // Release is signed with the debug key on purpose: phone and watch must share
        // a certificate for the Data Layer, and this is a sideloaded personal app.
        release {
            isMinifyEnabled = false
            signingConfig = signingConfigs.getByName("debug")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    // The HTTP client and settings are shared with the watch app.
    sourceSets["main"].kotlin.directories.add("../shared/src/main/kotlin")
}

dependencies {
    testImplementation("junit:junit:4.13.2")
    // org.json is Android-only; the unit tests need a real one to read the server's JSON.
    testImplementation("org.json:json:20231013")
    implementation("androidx.core:core-ktx:1.13.1")
    implementation("androidx.activity:activity-ktx:1.9.1")
    // Play Services drags in Fragment 1.1.0, which release lint rejects for the Activity Result API (needs 1.3.0+).
    implementation("androidx.fragment:fragment-ktx:1.8.5")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")
    implementation("com.google.android.gms:play-services-wearable:19.0.0")
    // Sends items that were saved while offline, in the background, once there is a connection.
    implementation("androidx.work:work-runtime:2.9.1")

}
