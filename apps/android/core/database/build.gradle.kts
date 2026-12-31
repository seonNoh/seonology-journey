plugins {
    id("journey.android.library")
    id("journey.hilt")
}

android { namespace = "com.seonology.journey.core.database" }

ksp { arg("room.schemaLocation", "$projectDir/schemas") }

dependencies {
    api(project(":core:model"))
    api(libs.room.runtime)
    implementation(libs.room.paging)
    implementation(libs.sqlite.bundled)
    implementation(libs.coroutines.android)
    ksp(libs.room.compiler)
    testImplementation(libs.robolectric)
}
