plugins {
    id("journey.android.feature")
    id("io.github.takahirom.roborazzi")
}

android { namespace = "com.seonology.journey.feature.places" }

dependencies {
    implementation(project(":core:media"))
    implementation(libs.activity.compose)
    implementation(libs.coil.compose)
    implementation(libs.coil.network.okhttp)
    implementation(libs.core.ktx)
    implementation(libs.hiltx.work)
    implementation(libs.maps.compose)
    implementation(libs.play.maps)
    implementation(libs.work.runtime)
    ksp(libs.hiltx.compiler)
    testImplementation(project(":core:testing"))
    testImplementation(libs.okhttp.mockwebserver)
    testImplementation(libs.work.testing)
    debugImplementation(libs.compose.ui.test.manifest)
}
