plugins {
    id("journey.android.feature")
    id("io.github.takahirom.roborazzi")
}

android { namespace = "com.seonology.journey.feature.today" }

dependencies {
    implementation(project(":core:auth"))
    implementation(libs.coil.compose)
    testImplementation(project(":core:testing"))
    debugImplementation(libs.compose.ui.test.manifest)
}
