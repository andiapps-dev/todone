plugins {
    // AGP 9.1+: required by androidx.appfunctions (and compileSdk 37). AGP 9 has
    // built-in Kotlin, so there is no kotlin-android plugin (see health-tracker's
    // android/build.gradle.kts for why).
    id("com.android.application") version "9.1.1" apply false
    // KSP 2.3+ is no longer tied to a Kotlin version.
    id("com.google.devtools.ksp") version "2.3.13" apply false
}
