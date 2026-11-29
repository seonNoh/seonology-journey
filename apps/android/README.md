# Journey Android

Journey 여정·현장 가이드의 Android 클라이언트. Kotlin, Jetpack Compose, Room, WorkManager, AppAuth, Retrofit으로 구성한다.

## 빌드 환경

- JDK 17
- Android SDK 35(compile·target), minSdk 26
- Gradle 8.10.2(wrapper 포함), AGP 8.7.2, Kotlin 2.0.21

```sh
cd apps/android
./gradlew lint testDebugUnitTest assembleDebug
```

## 빌드 설정

Gradle 속성(`-P`) 또는 환경 변수로 바꾼다. 둘 다 없으면 기본값을 쓴다.

| 속성 | 환경 변수 | 기본값 |
| --- | --- | --- |
| `journey.apiBase` | `JOURNEY_API_BASE` | `https://journey-api.seonology.com` |
| `journey.issuer` | `JOURNEY_OIDC_ISSUER` | `https://auth.seonology.com/realms/seonology-journey` |
| `journey.mapsApiKey` | `MAPS_API_KEY` | 없음(지도 영역에 안내 문구만 표시) |

- OIDC 클라이언트: `journey-android`, PKCE `S256`
- Redirect URI: `https://journey.seonology.com/auth/mobile-callback`(App Links, `autoVerify`)
- 인증서 로그인: 인가 요청에 `kc_idp_hint=x509-idp`
- FCM: `app/google-services.json`을 빌드 전에 넣으면 푸시를 켠다. 파일이 없으면 푸시만 끄고 나머지는 그대로 빌드한다. 이 파일은 `.gitignore` 대상이다. 푸시를 켠 빌드는 로그인 뒤와 토큰 갱신 때 `POST /api/v1/push/devices`로 토큰을 등록하고, 받은 `deviceId`를 WebSocket 접속(`?deviceId=`)에 붙인다.
- 릴리스 서명: `ANDROID_KEYSTORE_PATH`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`. 네 값이 없으면 debug keystore로 서명한다.

## API 모델 생성

`packages/api-schema/openapi.yaml`에서 kotlinx.serialization 모델을 만든다. `preBuild`가 이 작업에 의존하므로 일반 빌드에서도 다시 만들어진다.

```sh
./gradlew :app:openApiGenerate
```

- 생성기: `org.openapi.generator` 7.14.0, `kotlin` 생성기, `kotlinx_serialization`
- 출력: `app/build/generated/openapi/src/main/kotlin`, 패키지 `com.seonology.journey.api.model`
- `CardDetails`, `PresignUploadResponse`, `ContextAlertData`, `WsEnvelope`는 생성기가 다형 직렬화를 만들지 못해 `api/poly/Polymorphic.kt`의 봉인 형식으로 연결한다(`schemaMappings`).

## 구성

| 패키지 | 역할 |
| --- | --- |
| `auth` | AppAuth 로그인, Android Keystore 기반 Tink AEAD로 `AuthState` 암호화 저장, Refresh Token 갱신 직렬화 |
| `session` | 로그아웃 단일 종료 처리(위치 공유·실시간 연결·지오펜스·작업·FCM 등록·토큰·미러 정리, 업로드 대기열 유지) |
| `data` | Retrofit API, Room 미러(여정·일차·카드·바우처·지도 썸네일), 동기화 |
| `upload` | CameraX·공유 인텐트 → Room 대기열 → WorkManager(SHA-256 → presign → PUT → confirm), 동영상 첫 프레임 WebP 포스터 |
| `location` | 지오펜스(최대 50개), 출발 알림 작업, 2인 위치 공유 포그라운드 서비스 |
| `realtime` | `/ws/v1/trips/{tripId}` WebSocket(카드 변경, 상대 위치, 현장 알림). 종료 코드 `4401`이면 토큰 갱신 뒤 즉시 재접속 |
| `push` | FCM 수신, 기기 등록·삭제 |
| `ui` | 하단 내비게이션 5칸(일정, 주변 지도, 즉시 촬영, 갤러리, 설정·연동) |

## 목 서버

`tools/mock-api/mock_server.py`는 OpenAPI 응답 형식과 Keycloak 인가·토큰, WebSocket 방을 흉내 내는 개발용 서버이다. 표준 라이브러리만 쓴다.

```sh
python3 tools/mock-api/mock_server.py --port 8787 --public http://10.0.2.2:8787
./gradlew assembleDebug \
  -Pjourney.apiBase=http://10.0.2.2:8787 \
  -Pjourney.issuer=http://10.0.2.2:8787/realms/seonology-journey
```

- 디버그 빌드는 `http` issuer에 한해 평문 연결을 허용하고, 에뮬레이터 호스트(`10.0.2.2`)만 평문 통신을 허용한다.
- 같은 조건에서 인가 요청 주소를 `JourneyAuth` 로그 태그로 남긴다.
- `GET /mock/alert?type=nearby|departure`: 열린 WebSocket에 `context.alert`를 보낸다.
- `GET /mock/partner?battery=none`: 상대 위치를 다시 보낸다. `battery=none`이면 `battery_pct`를 뺀다.
- `GET /mock/ws-expire`: 열린 WebSocket의 접속 토큰을 무효로 하고 `4401`로 닫는다.
- `GET /mock/revoke-access`: 지금까지 낸 Access Token을 모두 무효로 한다. 다음 API 요청이 401을 받는다.
- `GET /mock/revoke-refresh`: 살아 있는 Refresh Token을 모두 폐기한다. 다음 갱신이 `invalid_grant`를 받는다.
- `GET /mock/ws`, `GET /mock/devices`, `GET /mock/uploads`, `GET /mock/log`: 열린 방, 등록 기기, 올라온 객체, 요청 기록.
- Refresh Token은 한 번 쓰면 폐기한다. 같은 값을 다시 보내면 `invalid_grant`를 돌려준다.
