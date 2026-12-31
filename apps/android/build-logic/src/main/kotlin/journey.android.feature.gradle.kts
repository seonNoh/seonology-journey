plugins {
    id("journey.android.compose")
    id("journey.hilt")
    id("org.jetbrains.kotlin.plugin.serialization")
}

dependencies {
    "implementation"(project(":core:model"))
    "implementation"(project(":core:database"))
    "implementation"(project(":core:sync"))
    "implementation"(project(":core:designsystem"))
    "implementation"(lib("adaptive"))
    "implementation"(lib("adaptive-layout"))
    "implementation"(lib("adaptive-navigation3"))
    "implementation"(lib("navigation3-runtime"))
    "implementation"(lib("lifecycle-runtime-compose"))
    "implementation"(lib("hiltx-viewmodel-compose"))
    "implementation"(lib("serialization-json"))
}
