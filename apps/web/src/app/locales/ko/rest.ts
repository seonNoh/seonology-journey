import { trips } from './trips'
import { plan } from './plan'
import { guide } from './guide'
import { media } from './media'
import { settings } from './settings'
import { calendar } from './calendar'
import { ledger } from './ledger'
import { checklist } from './checklist'
import { labels } from './labels'
import { book } from './book'
import { bookSettings } from './bookSettings'
import { receipt } from './receipt'
import { review } from './review'
import { places } from './places'
import { discover } from './discover'
import { areas } from './areas'
import { timeline } from './timeline'
import { zones } from './zones'
import { uploadQueue } from './uploadQueue'
import { albums } from './albums'
import { cleanup } from './cleanup'
import { share } from './share'
import { download } from './download'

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
  ...labels,
  ...book,
  ...bookSettings,
  ...receipt,
  ...review,
  ...places,
  ...discover,
  ...areas,
  ...timeline,
  ...zones,
  ...uploadQueue,
  ...albums,
  ...cleanup,
  ...share,
  ...download,
}
