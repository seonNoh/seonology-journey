plugins {
    id("journey.android.library")
    id("journey.hilt")
    id("org.jetbrains.kotlin.plugin.serialization")
}

android { namespace = "com.seonology.journey.core.notify" }

dependencies {
    api(project(":core:sync"))
    implementation(libs.core.ktx)
    implementation(platform(libs.firebase.bom))
    implementation(libs.firebase.messaging)
    testImplementation(libs.robolectric)
}
