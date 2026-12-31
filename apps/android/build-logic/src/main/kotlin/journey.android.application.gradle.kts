plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

android {
    compileSdk { version = release(Sdk.COMPILE) { minorApiLevel = Sdk.COMPILE_MINOR } }
    defaultConfig {
        minSdk = Sdk.MIN
        targetSdk = Sdk.TARGET
    }
    buildFeatures { compose = true }
    lint { ignoreTestSources = true } // AGP 9.4.1의 lint가 시험 코드 NetworkTest.kt를 분석하다가 멈춘다.
    testOptions {
        unitTests.all {
            it.useJUnitPlatform()
            it.failOnNoDiscoveredTests = false
        }
    }
}

kotlin { jvmToolchain(21) }

runTestsOneByOne()

dependencies {
    "implementation"(platform(lib("compose-bom")))
    "implementation"(lib("material3"))
}
