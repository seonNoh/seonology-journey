# Journey Android

여행 일정, 가계부와 영수증, 사진, 위치 안내를 제공하는 안드로이드 앱. Kotlin, Jetpack Compose, Navigation 3, Room 3, WorkManager, Hilt를 사용한다.

## 빌드 환경

| 항목 | 버전 |
| --- | --- |
| JDK | 21 |
| Android SDK | compile 37.1, target 37, min 31(Android 12) |
| Gradle, AGP, Kotlin | 9.8.1, 9.4.1, 2.5.0 |

라이브러리 버전은 `gradle/libs.versions.toml`, SDK 버전은 `build-logic/src/main/kotlin/Journey.kt`에 있다.

```sh
cd apps/android
./gradlew --max-workers=2 -Dorg.gradle.jvmargs=-Xmx2g -Pkotlin.compiler.execution.strategy=in-process \
  :core:model:test testDebugUnitTest lintDebug verifyRoborazziDebug :app:assembleDebug :app:assembleRelease
```

메모리가 4GiB인 CI 러너에 맞춘 옵션이다. `:core:model`은 JVM 모듈이라 시험을 따로 지정한다.

## 빌드 설정

Gradle 속성(`-P`), 환경 변수, 기본값 순서로 읽는다.

| 속성 | 환경 변수 | 기본값 |
| --- | --- | --- |
| `journey.apiBase` | `JOURNEY_API_BASE` | `https://journey-api.seonology.com` |
| `journey.issuer` | `JOURNEY_OIDC_ISSUER` | `https://auth.seonology.com/realms/seonology-journey` |
| `journey.mapsApiKey` | `MAPS_API_KEY` | 없음. 지도 자리에 안내 문구 표시 |
| | `ANDROID_VERSION_CODE`, `ANDROID_VERSION_NAME` | `1`, `0.1.0` |

- API 주소에는 호스트까지만 적는다. `/api/v1/`은 빌드가 붙인다.
- 푸시: `app/google-services.json`이 있으면 켜진다. 저장소에는 넣지 않는다.
- 릴리스 서명: `ANDROID_KEYSTORE_PATH`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`. 없으면 서명하지 않은 `app-release-unsigned.apk`가 나온다.
- 로그인: 클라이언트 `journey-android`, PKCE S256, App Links `https://journey.seonology.com/auth/mobile-callback`. 인증서 로그인은 `kc_idp_hint=x509-idp`를 보낸다.

## 모듈

| 모듈 | 역할 |
| --- | --- |
| `:app` | 시작 순서, 메뉴와 화면 이동, 로그인 화면, 바로가기, 공유 받기, 가계부 잠금, 로그아웃 단계 |
| `:core:model` | 금액, ID, 여행 규칙, 합치기. 안드로이드에 의존하지 않음 |
| `:core:network` | OpenAPI 모델, Retrofit, 토큰 첨부와 401 재시도, 쪽 처리 |
| `:core:auth` | AppAuth 로그인, 토큰 암호화 저장과 갱신, 로그아웃 순서 |
| `:core:database` | Room 테이블과 전송 대기열. 파일은 `journey-v2.db` |
| `:core:sync` | 변경 전송과 수신, 충돌 처리, WebSocket |
| `:core:media` | 사진과 동영상 전송, 공유 받기, 1.15.1 대기열 이전 |
| `:core:notify` | 알림 채널, 알림 표시, FCM 등록과 수신 |
| `:core:location` | 근처 알림, 출발 알림, 위치 공유 |
| `:core:designsystem` | 색, 글자, 아이콘, 공통 부품과 문구 |
| `:core:testing` | 화면 비교 조건과 시험 도우미 |
| `:feature:today` | 다음 일정, 다가오는 여행, 출발까지 남은 날, 확인함 |
| `:feature:ledger` | 가계부, 거래, 지출 입력, 예산, 정산, 영수증 촬영과 확인 |
| `:feature:trips` | 여행 목록, 일정, 지도, 주변, 준비물, 지출 보기, 달력 |
| `:feature:media` | 갤러리, 크게 보기, 촬영 |
| `:feature:settings` | 계정, 언어, 화면 모드, 가계부 잠금, 알림, 권한, 캘린더, 휴지통, 동기화 |
| `:widget`, `:core:capture` | 지출 위젯, 결제 알림과 교통카드. 앱에 포함하지 않음 |

### 자료 흐름

- 화면은 Room만 읽는다. 저장은 `SyncEngine.save`로 하며 화면 자료와 전송 대기열을 한 트랜잭션에 기록한다.
- `SyncWorker`가 대기열을 보내고 변경을 받는다. 앱이 보이는 동안에는 `/ws/v1/sync`, 그 밖에는 FCM 신호로 시작한다.
- 로그인이 만료되면 자료를 그대로 두고 「다시 로그인」을 표시한다. 자료는 로그아웃할 때와 다른 사람이 로그인할 때만 지운다.

### 가계부 잠금

- 잠그는 화면은 `app/.../LedgerLock.kt`의 `lockable`에 있다. 가계부, 거래, 영수증, 여행 지출의 새 화면을 추가하면 이 목록에도 넣는다.
- 앱을 벗어나고 5분이 지나거나 앱의 프로세스가 다시 시작되면 잠긴다. 영수증 촬영과 지출 입력은 잠그지 않는다.
- 잠그는 화면에는 `FLAG_SECURE`를 적용한다. 설정에서 잠금을 끄면 적용하지 않는다.

### 1.15.1과 공유하는 이름

바꾸면 덮어 설치한 뒤 로그인이 풀리거나 설정이 사라진다.

| 대상 | 이름 |
| --- | --- |
| 로그인 저장소 | `journey_auth`, `journey_auth_keyset`, Keystore `journey_auth_master_key` |
| 푸시 등록, 위치 공유, 출발 알림 기록 | `journey_push`, `journey_share`, `journey_departure` |
| 화면 모드 | `journey_ui`의 `theme_mode` |
| 알림 채널 | `departure`, `nearby`, `push`, `sharing` |

## API 모델

`packages/api-schema/openapi.yaml`에서 빌드할 때 생성한다. 다형 직렬화가 필요한 형식은 `:core:network`의 `api/poly/Polymorphic.kt`에 있다.

```sh
./gradlew :core:network:openApiGenerate
```

## 문구

모듈마다 `res/values/strings.xml`(한국어)과 `res/values-ja/strings.xml`(일본어)에 함께 추가한다. 한쪽만 있으면 lint의 `MissingTranslation` 오류로 빌드가 멈춘다.

## 화면 비교

접은 화면과 펼친 화면, 한국어와 일본어, 밝은 화면과 어두운 화면, 글자 100%와 200%의 16가지를 비교한다. 기준 그림은 각 모듈의 `src/test/screenshots/`에 있다.

```sh
./gradlew recordRoborazziDebug   # 기준 그림 갱신
./gradlew verifyRoborazziDebug   # 비교
```

## 가짜 서버

`tools/mock-api/mock_server.py`는 로그인, 여행과 사진 조회, 사진 전송, 여행 WebSocket을 제공한다. `/sync/changes`와 `/ws/v1/sync`가 없어 새 앱의 동기화에는 쓸 수 없다.

```sh
python3 tools/mock-api/mock_server.py --port 8787 --public http://10.0.2.2:8787
./gradlew :app:assembleDebug \
  -Pjourney.apiBase=http://10.0.2.2:8787 \
  -Pjourney.issuer=http://10.0.2.2:8787/realms/seonology-journey
```

디버그 빌드만 에뮬레이터 호스트 `10.0.2.2`에 평문으로 연결한다.

## 배포

`android-vX.Y.Z` 태그를 올리면 `gitea-android-release.yml`이 서명한 APK와 AAB를 만들어 Firebase App Distribution의 `internal` 그룹과 Gitea 릴리스에 올린다. 버전 코드는 X × 1,000,000 + Y × 1,000 + Z이다.
