plugins {
    id("journey.android.library")
    id("journey.hilt")
    id("org.jetbrains.kotlin.plugin.serialization")
}

android { namespace = "com.seonology.journey.core.sync" }

dependencies {
    api(project(":core:model"))
    api(project(":core:database"))
    api(project(":core:network"))
    implementation(libs.core.ktx)
    implementation(libs.work.runtime)
    implementation(libs.hiltx.work)
    implementation(libs.serialization.json)
    implementation(libs.okhttp)
    ksp(libs.hiltx.compiler)
    testImplementation(libs.okhttp.mockwebserver)
    testImplementation(libs.robolectric)
    testImplementation(libs.work.testing)
}
