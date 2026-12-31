plugins {
    id("com.google.devtools.ksp")
    id("com.google.dagger.hilt.android")
}

dependencies {
    "implementation"(lib("hilt-android"))
    "ksp"(lib("hilt-compiler"))
    "ksp"(lib("kotlin-metadata")) // Hilt에 들어 있는 판은 Kotlin 2.4까지만 읽는다
}
