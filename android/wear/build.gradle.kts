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
        versionCode = 1
        versionName = "0.1"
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
    implementation("com.google.android.gms:play-services-wearable:19.0.0")
}
