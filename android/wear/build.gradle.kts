plugins {
    id("com.android.application")
}

android {
    namespace = "com.andiapps.todonevoice.wear"
    compileSdk = 37

    defaultConfig {
        // SAME applicationId as the phone app, on purpose (Data Layer delivery).
        applicationId = "com.andiapps.todonevoice"
        minSdk = 30
        targetSdk = 37
        versionCode = 38
        versionName = "1.18.1"
    }

    buildTypes {
        debug { isMinifyEnabled = false }
        release {
            isMinifyEnabled = false
            signingConfig = signingConfigs.getByName("debug")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    sourceSets["main"].kotlin.directories.add("../shared/src/main/kotlin")
}

dependencies {
    implementation("androidx.core:core-ktx:1.13.1")
    implementation("androidx.activity:activity-ktx:1.9.1")
    // Play Services drags in Fragment 1.1.0, which release lint rejects for the Activity Result API (needs 1.3.0+).
    implementation("androidx.fragment:fragment-ktx:1.8.5")
    implementation("com.google.android.gms:play-services-wearable:19.0.0")
    // Sends items that were saved while offline, in the background, once there is a connection.
    implementation("androidx.work:work-runtime:2.9.1")
}
