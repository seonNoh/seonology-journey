import type * as ko from '../ko/common'

export const common: typeof ko.common = {
  common: {
    loading: '読み込み中',
    error: '問題が発生しました。もう一度お試しください。',
    retry: '再試行',
    back: '戻る',
    cancel: 'キャンセル',
    close: '閉じる',
    delete: '削除',
    edit: '編集',
    save: '保存',
    search: '検索',
    searching: '検索中',
    noResults: '結果がありません',
    notFound: 'ページが見つかりません',
    unset: '未設定',
    undo: '元に戻す',
    reload: '再読み込み',
    loadFailed: '画面を読み込めませんでした。再読み込みしてください。',
  },
  presence: {
    online: 'オンライン',
    offline: 'オフライン',
  },
  country: {
    KR: '韓国',
    JP: '日本',
    OTHER: 'その他',
  },
  map: {
    label: '地図',
    unavailable: '地図を表示するには Google Maps API キー(VITE_GOOGLE_MAPS_API_KEY)が必要です。',
  },
}
