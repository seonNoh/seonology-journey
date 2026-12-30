import org.openapitools.generator.gradle.plugin.tasks.GenerateTask

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.android)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
    alias(libs.plugins.ksp)
    alias(libs.plugins.openapi.generator)
}

// FCM 설정 파일은 저장소에 두지 않는다. 빌드 전에 app/google-services.json 을 주입하면
// google-services 플러그인을 적용해 푸시를 켜고, 없으면 푸시만 끈 채로 빌드한다.
val pushEnabled = file("google-services.json").exists()
if (pushEnabled) {
    apply(plugin = libs.plugins.google.services.get().pluginId)
}

// 빌드 속성(-P) 또는 환경 변수로 접속 대상을 바꾼다. 기본값은 운영 주소다.
fun buildSetting(property: String, env: String, default: String): String =
    (findProperty(property) as String?) ?: System.getenv(env) ?: default

val apiBase = buildSetting("journey.apiBase", "JOURNEY_API_BASE", "https://journey-api.seonology.com")
val oidcIssuer = buildSetting(
    "journey.issuer",
    "JOURNEY_OIDC_ISSUER",
    "https://auth.seonology.com/realms/seonology-journey",
)
val mapsApiKey = buildSetting("journey.mapsApiKey", "MAPS_API_KEY", "")

val openApiSpec = rootProject.file("../../packages/api-schema/openapi.yaml")
val openApiOutDir = layout.buildDirectory.dir("generated/openapi")

android {
    namespace = "com.seonology.journey"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.seonology.journey"
        minSdk = 26
        targetSdk = 35
        // versionCode/versionName: CI 가 ANDROID_VERSION_CODE / ANDROID_VERSION_NAME 환경변수로 주입.
        versionCode = (System.getenv("ANDROID_VERSION_CODE") ?: "1").toInt()
        versionName = System.getenv("ANDROID_VERSION_NAME") ?: "0.1.0"

        // AppAuth 기본 리디렉트 스킴 자리. 실제 리디렉트는 App Links(https)로 받는다.
        manifestPlaceholders["appAuthRedirectScheme"] = "com.seonology.journey"
        manifestPlaceholders["mapsApiKey"] = mapsApiKey

        buildConfigField("String", "API_BASE", "\"$apiBase\"")
        buildConfigField("String", "OIDC_ISSUER", "\"$oidcIssuer\"")
        buildConfigField("String", "OIDC_CLIENT_ID", "\"journey-android\"")
        buildConfigField("String", "OIDC_REDIRECT_URI", "\"https://journey.seonology.com/auth/mobile-callback\"")
        buildConfigField("String", "CERT_IDP_HINT", "\"x509-idp\"")
        buildConfigField("String", "WEB_BASE", "\"https://journey.seonology.com\"")
        buildConfigField("boolean", "PUSH_ENABLED", pushEnabled.toString())
        buildConfigField("boolean", "MAPS_ENABLED", mapsApiKey.isNotEmpty().toString())
    }

    signingConfigs {
        create("release") {
            // CI 에서 secrets 로 keystore 를 주입하지 않은 경우 debug keystore 로 폴백한다.
            val ksPath = System.getenv("ANDROID_KEYSTORE_PATH")
            if (ksPath != null && file(ksPath).exists()) {
                storeFile = file(ksPath)
                storePassword = System.getenv("ANDROID_KEYSTORE_PASSWORD") ?: ""
                keyAlias = System.getenv("ANDROID_KEY_ALIAS") ?: ""
                keyPassword = System.getenv("ANDROID_KEY_PASSWORD") ?: ""
            } else {
                val debugKs = file(System.getProperty("user.home") + "/.android/debug.keystore")
                if (debugKs.exists()) {
                    storeFile = debugKs
                    storePassword = "android"
                    keyAlias = "androiddebugkey"
                    keyPassword = "android"
                }
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            signingConfig = signingConfigs.getByName("release")
        }
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions { jvmTarget = "17" }

    sourceSets["main"].java.srcDir(openApiOutDir.map { it.dir("src/main/kotlin") })

    packaging {
        resources.excludes += "/META-INF/{AL2.0,LGPL2.1}"
    }

    lint {
        // 생성된 API 모델은 검사 대상에서 뺀다.
        ignoreTestSources = true
        checkGeneratedSources = false
        abortOnError = true
        warningsAsErrors = false
    }

    testOptions {
        unitTests.isReturnDefaultValues = true
    }
}

ksp {
    arg("room.schemaLocation", "$projectDir/schemas")
}

// packages/api-schema/openapi.yaml 에서 kotlinx.serialization 모델을 만든다.
// 재생성: ./gradlew :app:openApiGenerate (컴파일 전에 자동 실행된다)
tasks.named<GenerateTask>("openApiGenerate") {
    generatorName.set("kotlin")
    inputSpec.set(openApiSpec.path)
    outputDir.set(openApiOutDir.get().asFile.path)
    packageName.set("com.seonology.journey.api")
    modelPackage.set("com.seonology.journey.api.model")
    cleanupOutput.set(true)
    validateSpec.set(false)
    globalProperties.set(
        mapOf(
            "models" to "",
            "modelDocs" to "false",
            "modelTests" to "false",
        ),
    )
    configOptions.set(
        mapOf(
            "serializationLibrary" to "kotlinx_serialization",
            "dateLibrary" to "string",
            "enumPropertyNaming" to "UPPERCASE",
            "sourceFolder" to "src/main/kotlin",
            "omitGradleWrapper" to "true",
        ),
    )
    openapiNormalizer.set(
        mapOf(
            "SIMPLIFY_ONEOF_ANYOF" to "true",
            "SIMPLIFY_BOOLEAN_ENUM" to "true",
        ),
    )
    // UUIDv7 식별자와 URI 는 문자열 그대로 다룬다.
    typeMappings.set(
        mapOf(
            "UUID" to "kotlin.String",
            "java.util.UUID" to "kotlin.String",
            "URI" to "kotlin.String",
            "java.net.URI" to "kotlin.String",
        ),
    )
    // 생성기(kotlin + kotlinx_serialization)는 discriminator 가 있는 oneOf 를 직렬화 가능한 형태로
    // 만들지 못한다. 이 네 형식만 손으로 쓴 봉인 형식(api/poly)으로 연결하고 나머지는 생성물을 쓴다.
    schemaMappings.set(
        mapOf(
            "JsonObject" to "kotlinx.serialization.json.JsonObject",
            "CardDetails" to "com.seonology.journey.api.poly.CardDetails",
            "PresignUploadResponse" to "com.seonology.journey.api.poly.PresignUploadResponse",
            "ContextAlertData" to "com.seonology.journey.api.poly.ContextAlertData",
            "WsEnvelope" to "com.seonology.journey.api.poly.WsEnvelope",
        ),
    )
    inputs.file(openApiSpec)
}

tasks.named("preBuild") { dependsOn("openApiGenerate") }

dependencies {
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.lifecycle.runtime.ktx)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(libs.androidx.lifecycle.service)
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.navigation.compose)
    implementation(libs.androidx.browser)

    implementation(platform(libs.androidx.compose.bom))
    implementation(libs.androidx.compose.ui)
    implementation(libs.androidx.compose.ui.tooling.preview)
    implementation(libs.androidx.compose.material3)
    implementation(libs.androidx.compose.material.icons)
    debugImplementation(libs.androidx.compose.ui.tooling)

    implementation(libs.kotlinx.coroutines.core)
    implementation(libs.kotlinx.coroutines.play.services)
    implementation(libs.kotlinx.serialization.json)

    implementation(libs.retrofit.core)
    implementation(libs.retrofit.kotlinx.serialization)
    implementation(libs.okhttp.core)

    implementation(libs.coil.compose)
    implementation(libs.appauth)
    implementation(libs.tink.android)
    implementation(libs.exifinterface)

    implementation(libs.room.runtime)
    implementation(libs.room.ktx)
    ksp(libs.room.compiler)

    implementation(libs.work.runtime.ktx)
    implementation(libs.play.services.location)
    implementation(libs.google.maps.compose)

    implementation(libs.camerax.core)
    implementation(libs.camerax.camera2)
    implementation(libs.camerax.lifecycle)
    implementation(libs.camerax.view)

    implementation(libs.firebase.messaging)

    testImplementation(libs.junit5.api)
    testRuntimeOnly(libs.junit5.engine)
    testImplementation(libs.kotlinx.coroutines.test)
    testImplementation(libs.okhttp.mockwebserver)
}

tasks.withType<Test>().configureEach {
    useJUnitPlatform()
}
