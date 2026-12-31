plugins {
    id("journey.android.feature")
    id("io.github.takahirom.roborazzi")
}

android { namespace = "com.seonology.journey.feature.media" }

dependencies {
    implementation(project(":core:media"))
    implementation(libs.activity.compose)
    implementation(libs.camera.camera2)
    implementation(libs.camera.compose)
    implementation(libs.camera.lifecycle)
    implementation(libs.coil.compose)
    implementation(libs.coil.network.okhttp)
    implementation(libs.core.ktx)
    testImplementation(project(":core:testing"))
    debugImplementation(libs.compose.ui.test.manifest)
}
