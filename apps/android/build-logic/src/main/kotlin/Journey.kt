import org.gradle.api.Project
import org.gradle.api.artifacts.MinimalExternalModuleDependency
import org.gradle.api.artifacts.VersionCatalogsExtension
import org.gradle.api.provider.Provider
import org.gradle.api.services.BuildService
import org.gradle.api.services.BuildServiceParameters
import org.gradle.api.tasks.testing.Test
import org.gradle.kotlin.dsl.getByType
import org.gradle.kotlin.dsl.registerIfAbsent
import org.gradle.kotlin.dsl.withType

object Sdk {
    const val MIN = 31
    const val COMPILE = 37
    const val COMPILE_MINOR = 1
    const val TARGET = 37
}

fun Project.lib(alias: String): Provider<MinimalExternalModuleDependency> =
    extensions.getByType<VersionCatalogsExtension>().named("libs").findLibrary(alias).get()

abstract class TestSlot : BuildService<BuildServiceParameters.None>

/** 화면 시험의 JVM은 하나가 1~2GB를 쓴다. 여러 모듈의 시험을 동시에 실행하지 않아 CI의 메모리 사용량을 줄인다. */
fun Project.runTestsOneByOne() {
    val slot = gradle.sharedServices.registerIfAbsent("testSlot", TestSlot::class) { maxParallelUsages.set(1) }
    tasks.withType<Test>().configureEach { usesService(slot) }
}
