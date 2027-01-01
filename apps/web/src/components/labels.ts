import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'

/**
 * 공통 부품의 기본 문구. 같은 키가 app/locales에 있으면 그 문구를 쓴다.
 */
export const LABELS = {
  ko: {
    'nav.today': '오늘',
    'nav.trips': '여행',
    'nav.photos': '사진',
    'nav.preferences': '설정',
    'nav.places': '장소',
    'nav.ledger': '가계부',
    'nav.household': '가계 현황',
    'nav.skip': '본문으로 건너뛰기',
    'nav.profile': '프로필',
    'capture.open': '기록하기',
    'capture.camera': '사진 찍기',
    'capture.photos': '사진 올리기',
    'capture.receipt': '영수증 찍기',
    'capture.expense': '지출 입력',
    'capture.place': '장소 기록',
    'sync.pending': '전송 대기',
    'sync.sending': '전송 중',
    'sync.attention': '확인 필요',
    'discard.title': '저장하지 않고 닫을까요?',
    'discard.message': '입력한 내용이 사라집니다.',
    'discard.confirm': '저장 안 하고 닫기',
    'discard.cancel': '계속 입력',
  },
  ja: {
    'nav.today': '今日',
    'nav.trips': '旅行',
    'nav.photos': '写真',
    'nav.preferences': '設定',
    'nav.places': '場所',
    'nav.ledger': '家計簿',
    'nav.household': '家計の状況',
    'nav.skip': '本文へスキップ',
    'nav.profile': 'プロフィール',
    'capture.open': '記録する',
    'capture.camera': '写真を撮る',
    'capture.photos': '写真をアップロード',
    'capture.receipt': 'レシートを撮る',
    'capture.expense': '支出を入力',
    'capture.place': '場所を記録',
    'sync.pending': '送信待ち',
    'sync.sending': '送信中',
    'sync.attention': '要確認',
    'discard.title': '保存せずに閉じますか？',
    'discard.message': '入力した内容は失われます。',
    'discard.confirm': '保存せずに閉じる',
    'discard.cancel': '入力を続ける',
  },
} as const

export type LabelKey = keyof (typeof LABELS)['ko']

export function useLabel(): (key: LabelKey) => string {
  const { t, i18n } = useTranslation()
  const lang = i18n.language?.startsWith('ja') ? 'ja' : 'ko'
  return useCallback((key) => t(key, { defaultValue: LABELS[lang][key] }), [t, lang])
}
