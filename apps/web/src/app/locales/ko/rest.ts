import { trips } from './trips'
import { plan } from './plan'
import { guide } from './guide'
import { media } from './media'
import { settings } from './settings'
import { calendar } from './calendar'
import { ledger } from './ledger'
import { checklist } from './checklist'

/** 첫 화면을 그린 뒤에 받는 문구 */
export const rest = {
  ...trips,
  ...plan,
  ...guide,
  ...media,
  ...settings,
  ...calendar,
  ...ledger,
  ...checklist,
}
