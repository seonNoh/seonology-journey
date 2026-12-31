import type { Translation } from '../ko/index'
import { first } from './first'
import { rest } from './rest'

/** 日本語。キー構造は ko と同一(型で強制) */
export const ja: Translation = { ...first, ...rest }
