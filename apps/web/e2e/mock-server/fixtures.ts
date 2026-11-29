import type { Rec } from './store'

export interface LodgingFixture {
  keys: string[]
  rec: Rec
}

export const LODGING: LodgingFixture[] = [
  {
    keys: ['신주쿠', 'shinjuku', '新宿', '도쿄', 'tokyo'],
    rec: {
      id: 'rk-shinjuku-granbell',
      provider: 'rakuten',
      name: '신주쿠 그랑벨 호텔',
      name_local: '新宿グランベルホテル',
      country_code: 'JP',
      address: '東京都新宿区歌舞伎町2-14-1',
      geom: { lat: 35.697, lng: 139.704 },
      phone: '+81-3-5155-2666',
      rating: 4.3,
      details: {
        category: 'lodging',
        hotel_type: 'hotel',
        check_in_time: '15:00',
        check_out_time: '11:00',
        meal_plan: 'breakfast',
        phone: '+81-3-5155-2666',
      },
    },
  },
  {
    keys: ['신주쿠', 'shinjuku', '新宿', '도쿄', 'tokyo'],
    rec: {
      id: 'rk-sunroute-shinjuku',
      provider: 'rakuten',
      name: '호텔 선루트 플라자 신주쿠',
      name_local: 'ホテルサンルートプラザ新宿',
      country_code: 'JP',
      address: '東京都渋谷区代々木2-3-1',
      geom: { lat: 35.6853, lng: 139.6999 },
      rating: 4.1,
      details: {
        category: 'lodging',
        hotel_type: 'hotel',
        check_in_time: '14:00',
        check_out_time: '11:00',
        meal_plan: 'none',
      },
    },
  },
  {
    keys: ['하코네', 'hakone', '箱根', '온천'],
    rec: {
      id: 'rk-hakone-yumoto',
      provider: 'rakuten',
      name: '하코네 유모토 료칸',
      name_local: '箱根湯本旅館',
      country_code: 'JP',
      address: '神奈川県足柄下郡箱根町湯本',
      geom: { lat: 35.2336, lng: 139.1037 },
      rating: 4.6,
      details: {
        category: 'lodging',
        hotel_type: 'ryokan',
        check_in_time: '15:00',
        check_out_time: '10:00',
        meal_plan: 'half_board',
        onsen_hours: '06:00-24:00',
      },
    },
  },
  {
    keys: ['부산', 'busan', '해운대'],
    rec: {
      id: 'nv-busan-haeundae',
      provider: 'naver',
      name: '해운대 오션 호텔',
      country_code: 'KR',
      address: '부산 해운대구 해운대해변로 264',
      geom: { lat: 35.1587, lng: 129.1604 },
      rating: 4.2,
      details: {
        category: 'lodging',
        hotel_type: 'hotel',
        check_in_time: '15:00',
        check_out_time: '11:00',
        meal_plan: 'none',
      },
    },
  },
]

export interface PlaceFixture {
  keys: string[]
  rec: Rec
}

export const PLACES: PlaceFixture[] = [
  {
    keys: ['시부야', 'shibuya', '渋谷', '전망'],
    rec: {
      id: 'gp-shibuya-sky',
      provider: 'google',
      name: '시부야 스카이',
      name_local: 'SHIBUYA SKY',
      country_code: 'JP',
      address: '東京都渋谷区渋谷2-24-12',
      geom: { lat: 35.6585, lng: 139.7022 },
      rating: 4.5,
    },
  },
  {
    keys: ['아사쿠사', 'asakusa', '浅草', '센소지', '사찰'],
    rec: {
      id: 'gp-sensoji',
      provider: 'google',
      name: '센소지',
      name_local: '浅草寺',
      country_code: 'JP',
      address: '東京都台東区浅草2-3-1',
      geom: { lat: 35.7148, lng: 139.7967 },
      rating: 4.6,
    },
  },
  {
    keys: ['라멘', '이치란', 'ramen', '一蘭'],
    rec: {
      id: 'gp-ichiran',
      provider: 'google',
      name: '이치란 라멘 신주쿠',
      name_local: '一蘭 新宿中央東口店',
      country_code: 'JP',
      address: '東京都新宿区新宿3-34-11',
      geom: { lat: 35.6909, lng: 139.7011 },
      rating: 4.2,
    },
  },
  {
    keys: ['제주', 'jeju', '성산'],
    rec: {
      id: 'gp-seongsan',
      provider: 'google',
      name: '성산일출봉',
      country_code: 'KR',
      address: '제주 서귀포시 성산읍 일출로 284-12',
      geom: { lat: 33.458, lng: 126.9425 },
      rating: 4.7,
    },
  },
]

export function matchFixtures<T extends { keys: string[]; rec: Rec }>(
  list: T[],
  q: string,
  country: string | null,
): Rec[] {
  const term = q.trim().toLowerCase()
  return list
    .filter(
      (f) =>
        (!country || f.rec.country_code === country) &&
        (f.keys.some((k) => term.includes(k.toLowerCase()) || k.toLowerCase().includes(term)) ||
          String(f.rec.name).toLowerCase().includes(term)),
    )
    .map((f) => f.rec)
}
