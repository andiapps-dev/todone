plugins {
    id("com.android.application")
    id("com.google.devtools.ksp")
}

android {
    namespace = "com.andiapps.todonevoice"
    // appfunctions needs compileSdk 37 and AGP 9.1+.
    compileSdk = 37

    defaultConfig {
        // The watch app uses the SAME applicationId on purpose: the Data Layer only
        // delivers between apps with the same package (see health-tracker's wear
        // module for the story).
        applicationId = "com.andiapps.todonevoice"
        minSdk = 26
        targetSdk = 37
        versionCode = 1
        versionName = "0.1"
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
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")
    implementation("com.google.android.gms:play-services-wearable:19.0.0")

    // Lets Gemini (and other agents) call "add a task" in this app.
    implementation("androidx.appfunctions:appfunctions:1.0.0")
    ksp("androidx.appfunctions:appfunctions-compiler:1.0.0")
}
