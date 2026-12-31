plugins { `kotlin-dsl` }

// 플러그인을 모두 여기에 두어 같은 클래스 로더에서 읽게 한다. 모듈에서는 버전 없이 id만 쓴다.
dependencies {
    implementation(libs.gradle.android)
    implementation(libs.gradle.kotlin)
    implementation(libs.gradle.kotlin.compose)
    implementation(libs.gradle.kotlin.serialization)
    implementation(libs.gradle.ksp)
    implementation(libs.gradle.hilt)
    implementation(libs.gradle.openapi)
    implementation(libs.gradle.roborazzi)
    implementation(libs.gradle.google.services)
}
