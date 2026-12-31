plugins {
    id("journey.android.library")
    id("journey.hilt")
    id("org.jetbrains.kotlin.plugin.serialization")
}

android { namespace = "com.seonology.journey.core.capture" }

dependencies {
    api(project(":core:model"))
    implementation(libs.serialization.json)
    implementation(libs.coroutines.android)
}
