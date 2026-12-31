plugins {
    // build-logic의 플러그인을 루트에 한 번 올려 두면 모든 모듈이 버전 없이 id만으로 쓸 수 있다.
    id("journey.android.library") apply false
}
