const apiBase = (import.meta.env.VITE_API_BASE ?? 'https://journey-api.seonology.com').replace(
  /\/$/,
  '',
)

export const env = {
  apiBase,
  wsBase: (import.meta.env.VITE_WS_BASE ?? apiBase.replace(/^http/, 'ws')).replace(/\/$/, ''),
  keycloakUrl: (import.meta.env.VITE_KEYCLOAK_URL ?? 'https://auth.seonology.com').replace(
    /\/$/,
    '',
  ),
  keycloakRealm: import.meta.env.VITE_KEYCLOAK_REALM ?? 'seonology-journey',
  keycloakClientId: import.meta.env.VITE_KEYCLOAK_CLIENT_ID ?? 'journey-web',
  /** Google OAuth 클라이언트 ID. 공개 값이며 비밀 값(client secret)은 서버만 가진다. */
  googleClientId: import.meta.env.VITE_GOOGLE_OAUTH_CLIENT_ID ?? '',
  /** Google Maps JavaScript API 키. 빌드 시 환경 변수로만 받는다. 비우면 지도 자리에 안내 문구를 보인다. */
  googleMapsApiKey: import.meta.env.VITE_GOOGLE_MAPS_API_KEY ?? '',
  /** 고급 마커용 Cloud 지도 ID. 비우면 개발용 `DEMO_MAP_ID`를 쓴다. */
  googleMapsMapId: import.meta.env.VITE_GOOGLE_MAPS_MAP_ID ?? '',
  /** `mock`이면 키 없이 도는 시험용 지도(e2e 전용) */
  mapProvider: import.meta.env.VITE_MAP_PROVIDER === 'mock' ? 'mock' : 'google',
} as const

export const GOOGLE_CALENDAR_SCOPES = [
  'https://www.googleapis.com/auth/calendar.events',
  'https://www.googleapis.com/auth/calendar.calendarlist.readonly',
] as const

/** 인증서 브로커 IdP 별칭(설계서 4.2) */
export const X509_IDP_HINT = 'x509-idp'
