import { first } from './first'
import { rest } from './rest'

/** 한국어(기본). 키 구조는 ja와 같아야 한다 */
export const ko = { ...first, ...rest }

export type Translation = typeof ko
