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
  /** Google Maps JavaScript API 키. 빌드 시 환경 변수로만 받는다. 비우면 지도 자리에 안내 문구를 보인다. */
  googleMapsApiKey: import.meta.env.VITE_GOOGLE_MAPS_API_KEY ?? '',
  /**
   * 고급 마커용 Cloud 지도 ID. 비우면 개발 서버(`import.meta.env.DEV`)에서만 `DEMO_MAP_ID`로 대체한다.
   * 운영 빌드에서 비어 있으면 `vite build`가 실패한다(vite.config.ts).
   */
  googleMapsMapId:
    import.meta.env.VITE_GOOGLE_MAPS_MAP_ID || (import.meta.env.DEV ? 'DEMO_MAP_ID' : ''),
  /** `mock`이면 키 없이 도는 시험용 지도(e2e 전용) */
  mapProvider: import.meta.env.VITE_MAP_PROVIDER === 'mock' ? 'mock' : 'google',
} as const

/** 인증서 브로커 IdP 별칭(설계서 4.2) */
export const X509_IDP_HINT = 'x509-idp'
