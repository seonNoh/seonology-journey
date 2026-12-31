import type * as ko from '../ko/upload'

export const upload: typeof ko.upload = {
  upload: {
    button: '写真をアップロード',
    title: 'アップロード',
    noTrip: '写真を追加する旅程を先に開いてください。',
    done: '{{count}} 枚をアップロードしました。',
    state: {
      queued: '待機',
      hash: '確認中',
      presign: '準備中',
      put: '送信中',
      poster: 'プレビュー作成中',
      confirm: '登録中',
      done: '完了',
      duplicate: '登録済み',
      error: '失敗',
    },
    networkError: 'インターネット接続が切れたため、アップロードできませんでした。',
    storageError: '写真の保存先にアップロードできませんでした。もう一度お試しください。',
    serverError: 'アップロードの準備ができませんでした。もう一度お試しください。',
    retry: '再アップロード',
  },
}
