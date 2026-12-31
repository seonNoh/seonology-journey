plugins {
    id("journey.android.compose")
    id("journey.hilt")
}

android { namespace = "com.seonology.journey.widget" }

dependencies {
    implementation(project(":core:database"))
    implementation(project(":core:designsystem"))
    implementation(libs.glance.appwidget)
    implementation(libs.glance.material3)
}
