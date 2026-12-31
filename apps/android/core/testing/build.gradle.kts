plugins { id("journey.android.compose") }

android { namespace = "com.seonology.journey.core.testing" }

dependencies {
    api(project(":core:designsystem"))
    api(libs.compose.ui.test.junit4)
    api(libs.robolectric)
    api(libs.roborazzi)
    api(libs.roborazzi.compose)
    api(libs.turbine)
}
