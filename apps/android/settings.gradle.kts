pluginManagement {
    includeBuild("build-logic")
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
    }
}

rootProject.name = "journey-android"

include(":app", ":widget")
include(":core:model", ":core:auth", ":core:network", ":core:database", ":core:sync", ":core:media", ":core:capture", ":core:designsystem", ":core:testing")
include(":core:notify", ":core:location")
include(":feature:today", ":feature:trips", ":feature:media", ":feature:settings", ":feature:ledger", ":feature:places")
