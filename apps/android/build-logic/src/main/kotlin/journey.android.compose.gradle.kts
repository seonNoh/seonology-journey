plugins {
    id("journey.android.library")
    id("org.jetbrains.kotlin.plugin.compose")
}

android { buildFeatures { compose = true } }

dependencies {
    "implementation"(platform(lib("compose-bom")))
    "implementation"(lib("compose-ui"))
    "implementation"(lib("compose-foundation"))
    "implementation"(lib("material3"))
    "implementation"(lib("compose-ui-tooling-preview"))
    "debugImplementation"(lib("compose-ui-tooling"))
}
