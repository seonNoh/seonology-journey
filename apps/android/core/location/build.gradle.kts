plugins {
    id("journey.android.library")
    id("journey.hilt")
    id("org.jetbrains.kotlin.plugin.serialization")
}

android { namespace = "com.seonology.journey.core.location" }

dependencies {
    api(project(":core:notify"))
    implementation(project(":core:designsystem")) // 금액 표시
    implementation(libs.core.ktx)
    implementation(libs.play.location)
    implementation(libs.work.runtime)
    implementation(libs.hiltx.work)
    ksp(libs.hiltx.compiler)
    testImplementation(libs.robolectric)
    testImplementation(libs.work.testing)
}
