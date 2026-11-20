plugins {
    // AGP 9 has built-in Kotlin, so there is no kotlin-android plugin (see health-tracker's
    // android/build.gradle.kts for why).
    id("com.android.application") version "9.1.1" apply false
}
