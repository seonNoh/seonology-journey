plugins {
    id("journey.android.feature")
    id("io.github.takahirom.roborazzi")
}

android {
    namespace = "com.seonology.journey.feature.settings"
    // `:core:auth`에 들어 있는 AppAuth의 매니페스트에 있는 자리. 앱에 넣을 때는 `:app`의 값이 쓰인다.
    defaultConfig.manifestPlaceholders["appAuthRedirectScheme"] = "com.seonology.journey"
}

dependencies {
    implementation(project(":core:auth"))
    implementation(project(":core:location"))
    implementation(project(":core:media"))
    implementation(project(":core:notify"))
    implementation(libs.activity.compose)
    implementation(libs.browser)
    implementation(libs.core.ktx)
    implementation(libs.work.runtime)

    testImplementation(project(":core:testing"))
    debugImplementation(libs.compose.ui.test.manifest)
}
