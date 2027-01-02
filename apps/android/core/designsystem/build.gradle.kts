plugins {
    id("journey.android.compose")
    id("io.github.takahirom.roborazzi")
}

android { namespace = "com.seonology.journey.core.designsystem" }

dependencies {
    api(project(":core:model"))
    api(libs.adaptive) // 접힘 자세
    implementation(libs.activity.compose)
    implementation(libs.coroutines.core)

    testImplementation(project(":core:testing"))
    debugImplementation(libs.compose.ui.test.manifest)
}
