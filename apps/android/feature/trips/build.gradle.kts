plugins {
    id("journey.android.feature")
    id("io.github.takahirom.roborazzi")
}

android { namespace = "com.seonology.journey.feature.trips" }

dependencies {
    implementation(libs.activity.compose)
    implementation(libs.core.ktx)
    implementation(libs.coil.compose)
    implementation(libs.coil.network.okhttp)
    implementation(libs.maps.compose)
    implementation(libs.play.maps)
    testImplementation(project(":core:testing"))
    debugImplementation(libs.compose.ui.test.manifest)
}
