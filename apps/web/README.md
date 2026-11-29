# Journey 웹

React 19, Vite 8, TypeScript, Tailwind CSS 4로 만든 SPA입니다. 지도는 Google Maps JavaScript API(`@vis.gl/react-google-maps`)입니다. 인증은 Keycloak(Authorization Code + PKCE `S256`)을 씁니다.

## 명령

| 용도      | 명령                                               |
| --------- | -------------------------------------------------- |
| 개발 서버 | `pnpm --filter @seonology/journey-web dev`         |
| 타입 검사 | `pnpm --filter @seonology/journey-web typecheck`   |
| 단위 시험 | `pnpm --filter @seonology/journey-web test`        |
| 빌드      | `pnpm --filter @seonology/journey-web build`       |
| 목 서버   | `pnpm --filter @seonology/journey-web mock:server` |
| e2e       | `pnpm --filter @seonology/journey-web test:e2e`    |

## 환경 변수

모두 빌드 시점 공개 값입니다. 비밀 값은 넣지 않습니다.

| 이름                          | 기본값                                               |
| ----------------------------- | ---------------------------------------------------- |
| `VITE_API_BASE`               | `https://journey-api.seonology.com`                  |
| `VITE_WS_BASE`                | `VITE_API_BASE`의 `ws` 주소                          |
| `VITE_KEYCLOAK_URL`           | `https://auth.seonology.com`                         |
| `VITE_KEYCLOAK_REALM`         | `seonology-journey`                                  |
| `VITE_KEYCLOAK_CLIENT_ID`     | `journey-web`                                        |
| `VITE_GOOGLE_OAUTH_CLIENT_ID` | 빈 값(비우면 캘린더 연결 버튼이 안내 문구를 냅니다)  |
| `VITE_GOOGLE_MAPS_API_KEY`    | 빈 값(비우면 지도 자리에 안내 문구를 보입니다)       |
| `VITE_GOOGLE_MAPS_MAP_ID`     | 빈 값(비우면 개발용 `DEMO_MAP_ID`)                   |
| `VITE_MAP_PROVIDER`           | 빈 값. `mock`이면 키 없이 도는 시험용 지도(e2e 전용) |

## 배포

nginx가 `:8080`에서 `dist`를 서빙합니다. `https://journey.seonology.com`은 Traefik ingress가 받습니다.
`public/.well-known/assetlinks.json`의 지문 값은 자리 표시 문자열입니다. 릴리스 서명 인증서의 SHA-256 지문으로 바꿔야 Android 앱 링크가 검증됩니다.
