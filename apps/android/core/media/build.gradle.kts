plugins {
    id("journey.android.library")
    id("journey.hilt")
    id("org.jetbrains.kotlin.plugin.serialization")
}

android { namespace = "com.seonology.journey.core.media" }

dependencies {
    api(project(":core:model"))
    implementation(project(":core:database"))
    implementation(project(":core:network"))
    implementation(project(":core:sync"))
    implementation(libs.core.ktx)
    implementation(libs.work.runtime)
    implementation(libs.hiltx.work)
    implementation(libs.exifinterface)
    implementation(libs.face.detection) // 모델은 Play 서비스가 내려받는다
    implementation(libs.retrofit)
    implementation(libs.retrofit.serialization)
    implementation(libs.media3.transformer)
    implementation(libs.media3.effect)
    ksp(libs.hiltx.compiler)
    testImplementation(libs.okhttp.mockwebserver)
    testImplementation(libs.robolectric)
    testImplementation(libs.work.testing)
}
