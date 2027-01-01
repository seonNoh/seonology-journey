plugins {
    id("journey.android.feature")
    id("io.github.takahirom.roborazzi")
}

android { namespace = "com.seonology.journey.feature.ledger" }

dependencies {
    implementation(libs.activity.compose)
    implementation(libs.camera.camera2)
    implementation(libs.camera.compose)
    implementation(libs.camera.lifecycle)
    implementation(libs.coil.compose)
    implementation(libs.coil.network.okhttp)
    implementation(libs.core.ktx)
    implementation(libs.document.scanner)
    implementation(libs.exifinterface)
    implementation(libs.hiltx.work)
    implementation(libs.text.recognition.japanese)
    implementation(libs.text.recognition.korean)
    implementation(libs.work.runtime)
    ksp(libs.hiltx.compiler)
    testImplementation(project(":core:testing"))
    testImplementation(libs.okhttp.mockwebserver)
    testImplementation(libs.work.testing)
    debugImplementation(libs.compose.ui.test.manifest)
}
