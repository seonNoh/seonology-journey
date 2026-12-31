import { common } from './common'
import { errors } from './errors'
import { nav } from './nav'
import { auth } from './auth'
import { today } from './today'
import { category } from './category'
import { upload } from './upload'

/** 첫 화면(메뉴, 오늘, 올리기, 오류)에 필요한 문구. 다른 화면의 문구는 rest에 둔다 */
export const first = {
  ...common,
  ...errors,
  ...nav,
  ...auth,
  ...today,
  ...category,
  ...upload,
}
