import { bad, route } from '../http'
import { visitedAreas } from '../places'
import { AREA_TOTALS } from '../places-seed'

route(
  'GET',
  '/api/v1/areas/visited',
  'getVisitedAreas',
  (c) => {
    const country = c.query.get('country')!
    if (!(country in AREA_TOTALS)) throw bad('경계 자료가 있는 나라는 JP와 KR입니다.')
    return { status: 200, body: visitedAreas(country, c.user) }
  },
  { strict: true },
)
