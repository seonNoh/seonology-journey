import { addDays, buildCard, dateInTz, dayIdFor, jstIso, store, type Rec } from './store'
import { nowIso, subOf, uuidv7 } from './util'

/** 장소, 방문, 추천의 예시 자료. 장소 이름, 좌표, 평가, 메뉴는 모두 지어낸 값이다 */

const [SEON, KKOGU] = [subOf('seon'), subOf('kkogu')]

export type PlaceSource = 'user' | 'overture' | 'osm' | 'tourapi' | 'road_station'

export interface Area {
  country: 'JP' | 'KR'
  name: string
  prefecture: string
  /** 한국 지역의 일본어 이름은 서버에도 없다 */
  ko: string | null
  lat: number
  lng: number
}

/** 이름과 도도부현은 `areas.csv`와 같고, 좌표는 가장 큰 폴리곤의 중심이다 */
export const AREAS: Record<string, Area> = Object.fromEntries(
  (
    [
      ['09206', 'JP', '日光市', '栃木県', '닛코시', 36.8188, 139.5812],
      ['11201', 'JP', '川越市', '埼玉県', '가와고에시', 35.9115, 139.4792],
      ['11207', 'JP', '秩父市', '埼玉県', '지치부시', 35.9597, 138.9335],
      ['12205', 'JP', '館山市', '千葉県', '다테야마시', 34.9716, 139.8619],
      ['13101', 'JP', '千代田区', '東京都', '지요다구', 35.6877, 139.7546],
      ['13104', 'JP', '新宿区', '東京都', '신주쿠구', 35.7011, 139.709],
      ['13106', 'JP', '台東区', '東京都', '다이토구', 35.7155, 139.786],
      ['13113', 'JP', '渋谷区', '東京都', '시부야구', 35.6679, 139.6963],
      ['14204', 'JP', '鎌倉市', '神奈川県', '가마쿠라시', 35.33, 139.538],
      ['14382', 'JP', '箱根町', '神奈川県', '하코네마치', 35.2323, 139.0314],
      ['15461', 'JP', '湯沢町', '新潟県', '유자와마치', 36.8562, 138.8005],
      ['20321', 'JP', '軽井沢町', '長野県', '가루이자와마치', 36.3569, 138.5894],
      ['22205', 'JP', '熱海市', '静岡県', '아타미시', 35.0911, 139.0623],
      ['KR-11110', 'KR', '종로구', '서울특별시', '종로구', 37.5943, 126.9777],
      ['KR-11140', 'KR', '중구', '서울특별시', '중구', 37.56, 126.9959],
      ['KR-11440', 'KR', '마포구', '서울특별시', '마포구', 37.5594, 126.9082],
      ['KR-26350', 'KR', '해운대구', '부산광역시', '해운대구', 35.1937, 129.1537],
      ['KR-50110', 'KR', '제주시', '제주특별자치도', '제주시', 33.4386, 126.5289],
      ['KR-50130', 'KR', '서귀포시', '제주특별자치도', '서귀포시', 33.3244, 126.5819],
    ] as [string, 'JP' | 'KR', string, string, string, number, number][]
  ).map(([code, country, name, prefecture, ko, lat, lng]) => [
    code,
    { country, name, prefecture, ko, lat, lng },
  ]),
)

/** 소속이 정해지지 않은 지역(`所属未定地`). 방문한 지역과 전체 수에서 뺀다 */
export const UNASSIGNED_AREAS: readonly string[] = [
  '12000',
  '13000',
  '23000',
  '30000',
  '40000',
  '46000',
  '47000',
]

/** `areas.csv`의 지역 수(일본 1,899, 한국 256)에서 `UNASSIGNED_AREAS`를 뺀 값 */
export const AREA_TOTALS: Record<string, number> = { JP: 1899 - UNASSIGNED_AREAS.length, KR: 256 }

/** Seon의 기록 제외 구역. 육지가 아닌 바다 위의 지어낸 좌표이다 */
export const SEED_ZONE = { lat: 33.9816, lng: 140.5612, radius_m: 300 } as const

/** 타임라인 시험 파일의 장소 번호가 이 값이면 저장된 「食堂みなと」에 연결된다 */
export const SEED_GOOGLE_PLACE_ID = 'ChIJmock-minato-0001'

/** Google에만 있는 장소. 장소 찾기의 후보와 주변 추천의 Google 구역에 쓴다 */
export const GOOGLE_ONLY = [
  {
    id: 'ChIJmock-lighthouse-01',
    name: { original: '夜明けの灯台カフェ', ko: '새벽 등대 카페', ja: '夜明けの灯台カフェ' },
    address: '東京都新宿区架空町9-1',
    rating: 4.4,
  },
  {
    id: 'ChIJmock-clover-02',
    name: { original: 'クローバー製麺', ko: '클로버 제면소', ja: 'クローバー製麺' },
    address: '東京都新宿区架空町9-2',
    rating: 3.9,
  },
  {
    id: 'ChIJmock-harbor-03',
    name: { original: '港町書店', ko: '항구 마을 서점', ja: '港町書店' },
    address: '東京都新宿区架空町9-3',
    rating: 4.7,
  },
] as const

/** 주말 추천의 지역. 강설량은 토요일과 일요일의 합이고 `/__mock/discover`로 바꿀 수 있다 */
export interface WeekendSeed {
  area: string
  /** 당일과 1박의 점수. 없으면 그 일정에는 나오지 않는다 */
  day?: number
  night?: number
  minutes: number
  snow: number
  why: string[]
  places: string[]
}

interface PlaceSeed {
  source: PlaceSource
  category: string
  area: string
  name: string
  ko: string
  ja?: string
  lat: number
  lng: number
  /** 저장하지 않은 자료이면 목록에 나오지 않는다 */
  catalog?: boolean
  [extra: string]: unknown
}

/** 추천 이유를 만드는 사실은 `_`로 시작하는 칸에 둔다. 응답에는 나가지 않는다 */
function place(seed: PlaceSeed): Rec {
  const { source, category, area, name, ko, ja, lat, lng, catalog, ...over } = seed
  const row: Rec = {
    id: uuidv7(),
    source,
    name: { original: name, ko, ja: ja ?? name },
    category,
    country_code: area.startsWith('KR-') ? 'KR' : 'JP',
    area_code: area,
    area_name: AREAS[area]?.name ?? '所属未定地',
    address: null,
    phone: null,
    website: null,
    opening_hours: null,
    indoor: null,
    geom: { lat, lng },
    google_place_id: null,
    version: 1,
    _in_use: !catalog,
    ...over,
  }
  store.places.set(row.id, row)
  return row
}

const profile = (p: Rec, over: Rec) =>
  store.placeProfiles.set(p.id, {
    place_id: p.id,
    alias: null,
    memo: null,
    tags: [],
    cuisine: null,
    cover_media_id: null,
    hidden: false,
    version: 1,
    ...over,
  })

/** 별점과 다시 갈 뜻. `[별점, 1 | 0 | -1]` */
type Score = [number, number, string?]
const scores = (seon?: Score, kkogu?: Score): Rec[] =>
  (
    [
      [SEON, seon],
      [KKOGU, kkogu],
    ] as const
  ).flatMap(([user_sub, s]) =>
    s ? [{ user_sub, stars: s[0], again: s[1], comment: s[2] ?? null }] : [],
  )

function visit(p: Rec | null, at: string, over: Rec = {}): Rec {
  const timezone = p?.country_code === 'KR' ? 'Asia/Seoul' : 'Asia/Tokyo'
  const row: Rec = {
    id: uuidv7(),
    place_id: p?.id ?? null,
    place_name: p?.name.original ?? '',
    trip_id: null,
    day_id: null,
    card_id: null,
    state: 'confirmed',
    source: 'manual',
    arrived_at: at,
    left_at: new Date(Date.parse(at) + 55 * 60_000).toISOString(),
    timezone,
    visited_on: dateInTz(new Date(at), timezone),
    area_code: p?.area_code ?? null,
    geom: p?.geom ?? null,
    confidence: 1,
    visitors: [SEON, KKOGU],
    candidates: [],
    note: null,
    ratings: [],
    version: 1,
    _created_by: SEON,
    _created_at: at,
    _media_ids: [],
    _dedup_key: null,
    ...over,
  }
  store.visits.set(row.id, row)
  return row
}

function dish(v: Rec, name: string, name_ko: string, yen: number, over: Rec = {}): void {
  const row = {
    id: uuidv7(),
    visit_id: v.id,
    name,
    name_ko,
    price: { minor: yen, currency: 'JPY' },
    liked_by: [],
    disliked_by: [],
    comment: null,
    media_id: null,
    receipt_item_id: null,
    version: 1,
    ...over,
  }
  store.dishes.set(row.id, row)
}

function wish(p: Rec, by: string, over: Rec = {}): void {
  const row = {
    id: uuidv7(),
    place_id: p.id,
    trip_id: null,
    added_by: by,
    liked_by: [by],
    reason: null,
    source_url: null,
    tags: [],
    notify_nearby: true,
    archived_at: null,
    version: 1,
    created_at: nowIso(),
    ...over,
  }
  store.wishes.set(row.id, row)
}

/** 거래를 방문에 연결한다. 원래 예시의 금액과 버전은 그대로이다 */
function pay(t: Rec | undefined, v: Rec): void {
  if (t) Object.assign(t, { place_id: v.place_id, visit_id: v.id })
}

export const candidate = (p: Rec, confidence: number): Rec => ({
  name: p.name,
  category: p.category,
  address: p.address,
  geom: p.geom,
  catalog_id: p.id,
  google_place_id: p.google_place_id,
  confidence,
  source_text: null,
})

// ───────── 여러 쪽의 목록 ─────────
const FILLER_NAMES = [
  ['あかね', '노을'],
  ['いずみ', '샘물'],
  ['うぐいす', '꾀꼬리'],
  ['かすみ', '안개'],
  ['こはる', '봄볕'],
  ['さざなみ', '잔물결'],
  ['すずらん', '은방울'],
  ['つばめ', '제비'],
  ['なのはな', '유채꽃'],
  ['ほたる', '반딧불'],
] as const
const FILLER_KINDS = [
  ['restaurant', '食堂', '식당'],
  ['cafe', '喫茶', '찻집'],
  ['shopping', '雑貨店', '잡화점'],
  ['park', '公園', '공원'],
  ['museum', '美術館', '미술관'],
  ['bakery', 'パン工房', '빵집'],
] as const
const FILLER_AREAS = ['13101', '13104', '13113', 'KR-11140', 'KR-11440', 'KR-50110']
const FILLER_SOURCES = ['manual', 'photo', 'timeline', 'card', 'geofence']

/** 한 번씩 다녀온 장소 60곳. 기본 쪽 크기인 50곳을 넘긴다 */
function seedFillers(ago: (n: number) => string): void {
  for (let i = 0; i < 60; i++) {
    const [ja, ko] = FILLER_NAMES[i % 10]!
    const [category, jaKind, koKind] = FILLER_KINDS[Math.floor(i / 10)]!
    const code = FILLER_AREAS[(i + Math.floor(i / 6)) % 6]!
    const area = AREAS[code]!
    const names = { ko: `${ko} ${koKind}`, ja: `${ja}${jaKind}` }
    const p = place({
      source: i % 2 ? 'osm' : 'overture',
      category,
      area: code,
      name: area.country === 'KR' ? names.ko : names.ja,
      ...names,
      lat: Number((area.lat + ((i * 7) % 13) * 0.0009 - 0.0054).toFixed(5)),
      lng: Number((area.lng + ((i * 5) % 11) * 0.0011 - 0.0055).toFixed(5)),
      indoor: category !== 'park',
    })
    const again = i % 4 === 0 ? 1 : 0
    visit(p, jstIso(ago(130 + i * 9), '14:20'), {
      source: FILLER_SOURCES[i % 5],
      confidence: i % 5 ? 0.9 : 1,
      ratings: scores([3 + (i % 3), again], [3 + ((i + 1) % 3), again]),
    })
  }
}

// ───────── 이번 주말 ─────────
const COURSE = [
  ['cafe', 'カフェ', '카페', -0.004, 0.003],
  ['viewpoint', '見晴らし広場', '전망 광장', 0.002, 0.006],
  ['restaurant', '食堂', '식당', 0.005, -0.002],
] as const

function seedWeekend(): void {
  const add = (
    area: string,
    ja: string,
    ko: string,
    minutes: number,
    score: { day?: number; night?: number },
    why: string[],
    snow = 0,
  ): WeekendSeed => {
    const at = AREAS[area]!
    const places = COURSE.map(([category, jaKind, koKind, dLat, dLng], i) =>
      place({
        source: i === 1 ? 'osm' : 'overture',
        category,
        area,
        name: `${ja}${jaKind}`,
        ko: `${ko} ${koKind}`,
        lat: Number((at.lat + dLat).toFixed(5)),
        lng: Number((at.lng + dLng).toFixed(5)),
        catalog: true,
      }),
    )
    const row = { area, minutes, ...score, why, snow, places: places.map((p) => p.id) }
    store.weekendAreas.push(row)
    return row
  }
  add('14382', 'こもれび', '나뭇잎빛', 85, { day: 0.82, night: 0.77 }, ['long_ago', 'near'])
  add('11207', 'せせらぎ', '시냇물', 95, { day: 0.78, night: 0.5 }, ['season:maple', 'near'])
  add('14204', 'しおかぜ', '바닷바람', 60, { day: 0.74 }, ['season:sakura', 'near'])
  const tateyama = add('12205', 'なぎさ', '물결', 100, { day: 0.71, night: 0.7 }, [
    'road_station',
    'new_area',
  ])
  tateyama.places.push(
    place({
      source: 'road_station',
      category: 'road_station',
      area: '12205',
      name: '道の駅 なぎさの里',
      ko: '휴게소 물결 마을',
      lat: 34.9801,
      lng: 139.8702,
      catalog: true,
    }).id,
  )
  // 강설 15cm는 주의, 30cm는 제외하는 경계값이다
  add('20321', 'しらかば', '자작나무', 150, { day: 0.95, night: 0.95 }, ['new_area', 'near'], 15)
  add('15461', 'ゆきあかり', '눈빛', 165, { day: 0.9, night: 0.93 }, ['new_area', 'near'], 30)
  add('22205', 'みかん坂', '귤언덕', 105, { day: 0.55, night: 0.84 }, ['near', 'new_area'])
  add('09206', 'すぎなみき', '삼나무길', 130, { night: 0.8 }, ['new_area', 'near'])
}

// ───────── 전체 ─────────
function clear(): void {
  for (const m of [
    store.places,
    store.placeProfiles,
    store.visits,
    store.dishes,
    store.wishes,
    store.zones,
    store.dismissed,
  ])
    m.clear()
  store.cardsWithoutPlace.clear()
  store.weekendAreas = []
}

export function seedPlaces(ctx: {
  ongoing: string
  planned: string
  past: string
  today: string
}): void {
  clear()
  const ago = (n: number) => addDays(ctx.today, -n)
  const jst = (n: number, time: string) => jstIso(ago(n), time)
  const spent = (match: (t: Rec) => boolean) =>
    [...store.transactions.values()].filter((t) => !t.deleted_at && match(t))
  const shop = (name: string) => [...store.merchants.values()].find((m) => m.name === name)!

  // ───────── 저장한 장소 ─────────
  const minato = place({
    source: 'user',
    category: 'restaurant',
    area: '13104',
    name: '食堂みなと',
    ko: '식당 미나토',
    lat: 35.6921,
    lng: 139.704,
    address: '東京都新宿区架空町1-2-3',
    phone: '+81-3-0000-0101',
    opening_hours: 'Mo-Sa 11:00-21:00',
    indoor: true,
    google_place_id: SEED_GOOGLE_PLACE_ID,
    _open_until: '21:00',
    _hotpepper: true,
    _why: ['open_now', 'near'],
  })
  const hidamari = place({
    source: 'osm',
    category: 'cafe',
    area: '13104',
    name: '喫茶ひだまり',
    ko: '찻집 히다마리',
    lat: 35.6893,
    lng: 139.7005,
    address: '東京都新宿区架空町2-4',
    opening_hours: 'Mo-Su 08:00-19:00',
    indoor: true,
    _open_until: '19:00',
    _why: ['both_again', 'open_now'],
  })
  const tsukimi = place({
    source: 'user',
    category: 'shopping',
    area: '13113',
    name: '月見雑貨店',
    ko: '달맞이 잡화점',
    lat: 35.6832,
    lng: 139.6991,
    indoor: true,
  })
  const park = place({
    source: 'osm',
    category: 'park',
    area: '13113',
    name: '風見の丘公園',
    ko: '바람개비 언덕 공원',
    lat: 35.6839,
    lng: 139.6958,
    indoor: false,
    _season: 'sakura',
    _why: ['long_ago', 'near'],
  })
  const bakery = place({
    source: 'overture',
    category: 'bakery',
    area: '13104',
    name: '黒猫ベーカリー',
    ko: '검은 고양이 빵집',
    lat: 35.6934,
    lng: 139.6992,
  })
  const onsen = place({
    source: 'osm',
    category: 'onsen',
    area: '14382',
    name: '湯けむり小路の湯',
    ko: '김안개 골목 온천',
    lat: 35.2351,
    lng: 139.0338,
    indoor: true,
  })
  const coast = place({
    source: 'tourapi',
    category: 'waterside',
    area: 'KR-26350',
    name: '바람언덕 해변 산책로',
    ko: '바람언덕 해변 산책로',
    ja: '風の丘海辺の散歩道',
    lat: 35.1901,
    lng: 129.1602,
    indoor: false,
  })
  const noodle = place({
    source: 'user',
    category: 'restaurant',
    area: 'KR-50130',
    name: '바다식당',
    ko: '바다식당',
    ja: '海の食堂',
    lat: 33.3281,
    lng: 126.5852,
    indoor: true,
  })
  const landfill = place({
    source: 'osm',
    category: 'viewpoint',
    area: '13000',
    name: '埋立地の展望広場',
    ko: '매립지 전망 광장',
    lat: 35.5993,
    lng: 139.8142,
  })
  // 같은 가게가 두 번 저장된 예. 합치기 시험에 쓴다
  const twin = place({
    source: 'overture',
    category: 'restaurant',
    area: '13104',
    name: '食堂ミナト 新宿',
    ko: '식당 미나토 신주쿠',
    lat: 35.6922,
    lng: 139.7041,
  })
  const clinic = place({
    source: 'overture',
    category: 'clinic',
    area: '13104',
    name: '青空クリニック',
    ko: '푸른하늘 의원',
    lat: 35.6917,
    lng: 139.7062,
  })

  // ───────── 가고 싶은 곳 ─────────
  const stardust = place({
    source: 'overture',
    category: 'museum',
    area: '13104',
    name: '星くず科学館',
    ko: '별가루 과학관',
    lat: 35.6952,
    lng: 139.7068,
    indoor: true,
    website: 'https://stardust.invalid/',
    _why: ['wish', 'near'],
  })
  const teahouse = place({
    source: 'tourapi',
    category: 'cafe',
    area: 'KR-11110',
    name: '별빛 한옥 찻집',
    ko: '별빛 한옥 찻집',
    ja: '星明かり韓屋茶屋',
    lat: 37.5921,
    lng: 126.9801,
    indoor: true,
  })
  const aquarium = place({
    source: 'overture',
    category: 'aquarium_zoo',
    area: '13113',
    name: '地下水族館あお',
    ko: '지하 수족관 아오',
    lat: 35.6861,
    lng: 139.7032,
    indoor: true,
    _budget: true,
    _why: ['rain_indoor', 'within_budget'],
  })
  const station = place({
    source: 'road_station',
    category: 'road_station',
    area: '11201',
    name: '道の駅 そよかぜの里',
    ko: '휴게소 산들바람 마을',
    lat: 35.8605,
    lng: 139.5216,
    _why: ['wish', 'near'],
  })
  wish(stardust, KKOGU, {
    liked_by: [KKOGU, SEON],
    reason: '별자리 해설을 듣고 싶음',
    tags: ['비 오는 날'],
    source_url: 'https://stardust.invalid/',
  })
  wish(aquarium, SEON, { trip_id: ctx.ongoing })
  wish(teahouse, SEON, { trip_id: null, notify_nearby: false })
  wish(station, KKOGU)
  wish(bakery, KKOGU, { archived_at: jst(30, '21:00') })

  // ───────── 새로운 곳 ─────────
  const fresh = (seed: Omit<PlaceSeed, 'catalog'>) => place({ ...seed, catalog: true } as PlaceSeed)
  fresh({
    source: 'osm',
    category: 'bar',
    area: '13104',
    name: '路地裏バー・ランプ',
    ko: '뒷골목 바 램프',
    lat: 35.6899,
    lng: 139.7048,
    indoor: true,
    _open_until: '23:30',
    _why: ['open_now', 'near'],
  })
  fresh({
    source: 'overture',
    category: 'cafe',
    area: '13104',
    name: 'コトリ珈琲',
    ko: '작은새 커피',
    lat: 35.6912,
    lng: 139.6996,
    indoor: true,
    _budget: true,
    _why: ['within_budget', 'rain_indoor'],
  })
  fresh({
    source: 'osm',
    category: 'viewpoint',
    area: '13113',
    name: '紅葉見晴らし台',
    ko: '단풍 전망대',
    lat: 35.6812,
    lng: 139.7001,
    indoor: false,
    _season: 'maple',
    _why: ['season', 'near'],
  })
  fresh({
    source: 'osm',
    category: 'park',
    area: '13104',
    name: '花あかりの庭',
    ko: '꽃등불 정원',
    lat: 35.6858,
    lng: 139.7092,
    indoor: false,
    _season: 'sakura',
    _why: ['season', 'near'],
  })
  fresh({
    source: 'overture',
    category: 'activity',
    area: '13106',
    name: 'ガラス工房しずく',
    ko: '유리 공방 물방울',
    lat: 35.7168,
    lng: 139.7841,
    indoor: true,
    _why: ['new_area', 'near'],
  })
  fresh({
    source: 'road_station',
    category: 'road_station',
    area: '11201',
    name: '道の駅 こもれび畑',
    ko: '휴게소 나뭇잎 밭',
    lat: 35.8391,
    lng: 139.5502,
    _why: ['road_station', 'near'],
  })

  // ───────── 방문 ─────────
  // 가계부 예시의 외식 거래마다 방문을 하나 만든다
  for (const [p, name] of [
    [minato, '食堂みなと'],
    [hidamari, '喫茶ひだまり'],
  ] as const) {
    const m = shop(name)
    m.place_id = p.id
    const rows = spent((t) => t.merchant_id === m.id && t.visibility === 'shared')
    rows.sort((a, b) => a.occurred_at.localeCompare(b.occurred_at))
    rows.forEach((t, i) => {
      const last = i === rows.length - 1
      const cafe = p === hidamari
      const v = visit(p, t.occurred_at, {
        source: 'receipt',
        confidence: 0.95,
        ratings: cafe
          ? scores([5, 1], [4, 1])
          : last
            ? scores([5, 1, '생선이 늘 좋다'], [2, 0, '자리가 좁다'])
            : scores([4, 1]),
      })
      pay(t, v)
      if (cafe) {
        dish(v, '固めプリン', '단단한 푸딩', 620, { liked_by: [SEON, KKOGU] })
        if (i % 2) dish(v, '深煎りブレンド', '진하게 볶은 블렌드', 580, { liked_by: [KKOGU] })
      } else {
        dish(v, 'アジフライ定食', '전갱이튀김 정식', 1180, {
          liked_by: [SEON],
          disliked_by: last ? [KKOGU] : [],
          comment: last ? '다음에는 소스를 따로' : null,
        })
        if (i % 3 === 0) dish(v, '日替わり小鉢', '오늘의 반찬', 380)
      }
    })
  }
  // Kkogu의 개인 지출이 붙은 방문. Seon에게는 금액이 보이지 않는다
  pay(
    spent((t) => t.visibility === 'private' && t.merchant_name === '작은 화장품점')[0],
    visit(tsukimi, jst(2, '15:30'), {
      visitors: [KKOGU],
      _created_by: KKOGU,
      ratings: scores(undefined, [4, 1]),
    }),
  )
  visit(park, jst(395, '10:10'), { source: 'photo', ratings: scores([5, 1], [4, 0]) })
  // 한 사람이 「그만」으로 평가하면 추천에 나오지 않는다
  visit(bakery, jst(70, '09:15'), { ratings: scores([1, -1, '너무 달다'], [5, 1]) })
  visit(onsen, jst(210, '16:00'), { source: 'card', ratings: scores([5, 1], [5, 1]) })
  visit(coast, jst(430, '11:30'), { source: 'timeline', confidence: 0.82 })
  visit(landfill, jst(150, '13:00'))
  visit(twin, jst(88, '12:10'), { ratings: scores([4, 1]) })
  visit(clinic, jst(45, '09:40'), { visitors: [SEON] })
  spent((t) => t.trip_id === ctx.past && t.merchant_name === '바다식당').forEach((t) =>
    pay(
      t,
      visit(noodle, t.occurred_at, {
        trip_id: ctx.past,
        day_id: dayIdFor(ctx.past, t.booked_on),
        source: 'receipt',
        confidence: 0.95,
        ratings: scores([5, 1], [3, 0]),
      }),
    ),
  )
  seedFillers(ago)

  // 확인할 방문: 후보 3곳, 장소가 정해진 1곳, 후보가 없는 1곳
  const photos = [...store.media.values()]
    .filter((m) => ['가부키초 밤거리', '라멘 한 그릇'].includes(m.item.ai_caption))
    .map((m) => m.item.id)
  const unsure = { state: 'suggested', visitors: [SEON] }
  visit(null, jst(1, '19:10'), {
    ...unsure,
    source: 'photo',
    confidence: 0.6,
    trip_id: ctx.ongoing,
    day_id: dayIdFor(ctx.ongoing, ago(1)),
    area_code: '13104',
    geom: { lat: 35.6915, lng: 139.7028 },
    candidates: [candidate(minato, 0.74), candidate(hidamari, 0.52), candidate(bakery, 0.31)],
    _media_ids: photos,
  })
  visit(park, jst(1, '10:05'), {
    ...unsure,
    source: 'geofence',
    confidence: 0.7,
    visitors: [KKOGU],
    candidates: [candidate(park, 0.7)],
    _created_by: KKOGU,
  })
  visit(null, jst(6, '17:25'), {
    ...unsure,
    source: 'timeline',
    confidence: 0.55,
    area_code: '13106',
    geom: { lat: 35.7139, lng: 139.7902 },
  })
  visit(clinic, jst(12, '18:00'), { ...unsure, state: 'rejected', source: 'photo' })

  // ───────── 메모와 구역 ─────────
  const cover = [...store.media.values()].find((m) => m.item.ai_caption === '라멘 한 그릇')
  profile(minato, {
    alias: '생선집',
    memo: '점심은 11시 반 전에 가기',
    tags: ['생선', '점심'],
    cuisine: '정식',
    cover_media_id: cover?.item.id ?? null,
    version: 3,
  })
  profile(onsen, { memo: '수건을 빌려준다', tags: ['온천'] })
  profile(clinic, { hidden: true })
  const zone = (user: string, label: string, lat: number, lng: number, radius_m: number) => {
    const id = uuidv7()
    store.zones.set(id, {
      id,
      label,
      geom: { lat, lng },
      radius_m,
      version: 1,
      _owner_sub: subOf(user),
    })
  }
  zone('seon', '연습 구역', SEED_ZONE.lat, SEED_ZONE.lng, SEED_ZONE.radius_m)
  zone('kkogu', 'Kkogu만 아는 구역', 33.8723, 140.6634, 200)

  // 좌표를 확실하게 찾지 못한 일정 카드
  const card = buildCard(ctx.planned, {
    day_id: null,
    category: 'visit_candidate',
    status: 'candidate',
    title: '골목 안 찻집',
    country_code: 'JP',
    place_name: '골목 안 찻집',
    sort_order: 2,
    created_by: 'kkogu',
    updated_by: 'kkogu',
    details: { category: 'visit_candidate', priority: 'want' },
  })
  store.cards.set(card.id, card)
  store.cardsWithoutPlace.add(card.id)

  seedWeekend()
}
