plugins {
    id("org.jetbrains.kotlin.jvm")
    id("org.jetbrains.kotlin.plugin.serialization")
}

kotlin { jvmToolchain(21) }

tasks.withType<Test>().configureEach { useJUnitPlatform() }

dependencies {
    "implementation"(lib("serialization-json"))
    "testImplementation"(lib("junit-jupiter"))
    "testRuntimeOnly"(lib("junit-launcher"))
}
