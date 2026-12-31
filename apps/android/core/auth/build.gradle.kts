plugins {
    id("journey.android.library")
    id("journey.hilt")
}

android {
    namespace = "com.seonology.journey.core.auth"
    // AppAuth의 매니페스트에 있는 자리. 앱에 넣을 때는 `:app`의 값이 쓰인다.
    defaultConfig.manifestPlaceholders["appAuthRedirectScheme"] = "com.seonology.journey"
}

dependencies {
    api(project(":core:network"))
    implementation(libs.appauth)
    implementation(libs.browser)
    implementation(libs.core.ktx)
    implementation(libs.tink.android)
    implementation(libs.coroutines.android)
    testImplementation(libs.robolectric)
    testImplementation(libs.okhttp.mockwebserver)
}
