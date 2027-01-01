plugins {
    id("journey.android.application")
    id("org.jetbrains.kotlin.plugin.serialization")
    id("journey.hilt")
    id("io.github.takahirom.roborazzi")
}

// FCM 설정 파일은 저장소에 두지 않는다. 빌드 전에 app/google-services.json을 넣으면 푸시를 켜고, 없으면 푸시만 끈 채로 빌드한다.
val pushEnabled = file("google-services.json").exists()
if (pushEnabled) apply(plugin = "com.google.gms.google-services")

/** 빌드 속성(-P), 환경 변수, 기본값 순서로 읽는다. */
fun setting(property: String, env: String, default: String): String =
    providers.gradleProperty(property).orElse(providers.environmentVariable(env)).getOrElse(default)

/** 호스트까지만 적은 주소. `/api/v1/`은 아래에서 붙인다. */
val apiHost = setting("journey.apiBase", "JOURNEY_API_BASE", "https://journey-api.seonology.com").trimEnd('/')
val oidcIssuer = setting("journey.issuer", "JOURNEY_OIDC_ISSUER", "https://auth.seonology.com/realms/seonology-journey")
val mapsApiKey = setting("journey.mapsApiKey", "MAPS_API_KEY", "")

android {
    namespace = "com.seonology.journey"

    defaultConfig {
        applicationId = "com.seonology.journey"
        // 태그 android-vX.Y.Z에서 CI가 계산한 값. X×1,000,000 + Y×1,000 + Z
        versionCode = providers.environmentVariable("ANDROID_VERSION_CODE").getOrElse("1").toInt()
        versionName = providers.environmentVariable("ANDROID_VERSION_NAME").getOrElse("0.1.0")

        // AppAuth의 기본 리디렉트 스킴 자리. 실제 리디렉트는 App Links(https)로 받는다.
        manifestPlaceholders["appAuthRedirectScheme"] = "com.seonology.journey"
        manifestPlaceholders["mapsApiKey"] = mapsApiKey

        buildConfigField("String", "API_BASE", "\"$apiHost/api/v1/\"")
        buildConfigField("String", "WEB_BASE", "\"https://journey.seonology.com\"")
        buildConfigField("String", "OIDC_ISSUER", "\"$oidcIssuer\"")
        buildConfigField("String", "OIDC_CLIENT_ID", "\"journey-android\"")
        buildConfigField("String", "OIDC_REDIRECT_URI", "\"https://journey.seonology.com/auth/mobile-callback\"")
        buildConfigField("String", "CERT_IDP_HINT", "\"x509-idp\"")
        buildConfigField("boolean", "PUSH_ENABLED", pushEnabled.toString())
        buildConfigField("boolean", "MAPS_ENABLED", mapsApiKey.isNotEmpty().toString())
    }

    signingConfigs {
        create("release") {
            val path = providers.environmentVariable("ANDROID_KEYSTORE_PATH").orNull
            if (path != null) {
                storeFile = file(path)
                storePassword = providers.environmentVariable("ANDROID_KEYSTORE_PASSWORD").get()
                keyAlias = providers.environmentVariable("ANDROID_KEY_ALIAS").get()
                keyPassword = providers.environmentVariable("ANDROID_KEY_PASSWORD").get()
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            // 키가 없으면 서명되지 않은 APK가 나오고 배포 단계의 인증서 확인에서 멈춘다. 디버그 키로 서명하지 않는다.
            signingConfig = signingConfigs.getByName("release").takeIf { it.storeFile != null }
        }
    }

    buildFeatures { buildConfig = true }

    androidResources { generateLocaleConfig = true }

    // 앱에서 언어를 바꾸므로 두 언어의 문구를 항상 함께 설치한다.
    bundle { language { enableSplit = false } }

    testOptions { unitTests.isIncludeAndroidResources = true }
}

dependencies {
    // `:core:capture`(결제 알림, 교통카드)는 6단계, `:widget`(지출 위젯)은 7단계에서 넣는다.
    implementation(project(":core:model"))
    implementation(project(":core:designsystem"))
    implementation(project(":core:network"))
    implementation(project(":core:auth"))
    implementation(project(":core:database"))
    implementation(project(":core:sync"))
    implementation(project(":core:media"))
    implementation(project(":core:notify"))
    implementation(project(":core:location"))
    implementation(project(":feature:today"))
    implementation(project(":feature:trips"))
    implementation(project(":feature:media"))
    implementation(project(":feature:settings"))
    implementation(project(":feature:ledger"))
    implementation(project(":feature:places"))
    implementation(libs.adaptive)
    implementation(libs.navigation3.runtime)
    implementation(libs.navigation3.ui)
    implementation(libs.lifecycle.viewmodel.navigation3)
    implementation(libs.lifecycle.runtime.compose)
    implementation(libs.activity.compose)
    implementation(libs.biometric)
    implementation(libs.core.ktx)
    implementation(libs.coil.compose)
    implementation(libs.coil.network.okhttp)
    implementation(libs.hiltx.work)
    implementation(libs.work.runtime)
    implementation(libs.serialization.json)
    implementation(libs.profileinstaller)
    ksp(libs.hiltx.compiler)

    testImplementation(project(":core:testing"))
    testImplementation(libs.junit.jupiter)
    testImplementation(libs.junit.vintage)
    testImplementation(libs.coroutines.test)
    testImplementation(libs.hilt.testing)
    testImplementation(libs.work.testing)
    testRuntimeOnly(libs.junit.launcher)
    kspTest(libs.hilt.compiler)
    debugImplementation(libs.compose.ui.test.manifest)
}
