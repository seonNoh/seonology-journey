plugins { id("com.android.library") }

android {
    compileSdk { version = release(Sdk.COMPILE) { minorApiLevel = Sdk.COMPILE_MINOR } }
    defaultConfig { minSdk = Sdk.MIN }
    lint { ignoreTestSources = true } // AGP 9.4.1의 lint가 시험 코드 NetworkTest.kt를 분석하다가 멈춘다.
    testOptions {
        unitTests.isIncludeAndroidResources = true
        unitTests.all {
            it.useJUnitPlatform()
            it.failOnNoDiscoveredTests = false // 시험이 없는 모듈에서 빌드를 멈추지 않는다.
        }
    }
}

kotlin { jvmToolchain(21) }

runTestsOneByOne()

dependencies {
    "testImplementation"(lib("junit-jupiter"))
    "testImplementation"(lib("junit-vintage"))
    "testRuntimeOnly"(lib("junit-launcher"))
    "testImplementation"(lib("coroutines-test"))
}
