import org.openapitools.generator.gradle.plugin.tasks.GenerateTask

plugins {
    id("journey.android.library")
    id("journey.hilt")
    id("org.jetbrains.kotlin.plugin.serialization")
    id("org.openapi.generator")
}

android { namespace = "com.seonology.journey.core.network" }

val spec = rootProject.file(providers.gradleProperty("journey.spec").getOrElse("../../packages/api-schema/openapi.yaml"))
val generated = layout.buildDirectory.dir("generated/openapi")

val openApiGenerate = tasks.named<GenerateTask>("openApiGenerate") {
    generatorName.set("kotlin")
    inputSpec.set(spec.path)
    outputDir.set(generated.get().asFile.path)
    packageName.set("com.seonology.journey.api")
    modelPackage.set("com.seonology.journey.api.model")
    cleanupOutput.set(true)
    validateSpec.set(false)
    globalProperties.set(mapOf("models" to "", "modelDocs" to "false", "modelTests" to "false"))
    configOptions.set(
        mapOf(
            "serializationLibrary" to "kotlinx_serialization",
            "dateLibrary" to "string",
            "enumPropertyNaming" to "UPPERCASE",
            "sourceFolder" to "src/main/kotlin",
            "omitGradleWrapper" to "true",
        ),
    )
    openapiNormalizer.set(mapOf("SIMPLIFY_ONEOF_ANYOF" to "true", "SIMPLIFY_BOOLEAN_ENUM" to "true"))
    typeMappings.set(
        mapOf(
            "UUID" to "kotlin.String",
            "java.util.UUID" to "kotlin.String",
            "URI" to "kotlin.String",
            "java.net.URI" to "kotlin.String",
        ),
    )
    // 생성기가 만들지 못하는 형식은 손으로 쓴 형식(api/poly)으로 연결한다.
    schemaMappings.set(
        mapOf(
            "CardDetails" to "com.seonology.journey.api.poly.CardDetails",
            "PresignUploadResponse" to "com.seonology.journey.api.poly.PresignUploadResponse",
            "ContextAlertData" to "com.seonology.journey.api.poly.ContextAlertData",
            "WsEnvelope" to "com.seonology.journey.api.poly.WsEnvelope",
            // 모르는 코드가 섞인 추천도 읽을 수 있도록 코드를 문자열로 받는다.
            "RecommendReason" to "com.seonology.journey.api.poly.RecommendReason",
            // 오프라인 계산과 화면이 같은 형식을 쓰도록 `:core:model`의 enum으로 연결한다.
            "TripStatus" to "com.seonology.journey.core.model.TripStatus",
            "CardCategory" to "com.seonology.journey.core.model.CardCategory",
            "CardStatus" to "com.seonology.journey.core.model.CardStatus",
            "TransitMode" to "com.seonology.journey.core.model.TransitMode",
            "PlaceCategory" to "com.seonology.journey.core.model.PlaceCategory",
            "VisitState" to "com.seonology.journey.core.model.VisitState",
            "VisitSource" to "com.seonology.journey.core.model.VisitSource",
            "JsonObject" to "kotlinx.serialization.json.JsonObject",
        ),
    )
}

// AGP 9는 srcDir에 태스크를 넘기는 방식을 막는다. 생성한 폴더를 variant의 소스로 등록한다.
abstract class CopyApiModels : DefaultTask() {
    @get:InputDirectory
    abstract val source: DirectoryProperty

    @get:OutputDirectory
    abstract val output: DirectoryProperty

    @get:Inject
    abstract val files: FileSystemOperations

    @TaskAction
    fun run() {
        files.sync {
            from(source.dir("src/main/kotlin"))
            into(output)
        }
    }
}

androidComponents.onVariants { variant ->
    val copy = tasks.register<CopyApiModels>("copyApiModels${variant.name.replaceFirstChar(Char::uppercase)}") {
        dependsOn(openApiGenerate)
        source.set(generated)
    }
    variant.sources.kotlin?.addGeneratedSourceDirectory(copy, CopyApiModels::output)
}

dependencies {
    api(project(":core:model"))
    api(libs.okhttp)
    api(libs.serialization.json)
    api(libs.coroutines.core)
    api(libs.retrofit)
    implementation(libs.retrofit.serialization)
    testImplementation(libs.okhttp.mockwebserver)
}
