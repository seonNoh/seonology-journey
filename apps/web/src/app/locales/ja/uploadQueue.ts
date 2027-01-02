import type * as ko from '../ko/uploadQueue'

export const uploadQueue: typeof ko.uploadQueue = {
  uploadQueue: {
    title: 'アップロード',
    done: '{{count}} 枚をアップロードしました。',
    state: {
      queued: '待機',
      hash: '確認中',
      presign: '準備中',
      put: '送信中',
      poster: 'プレビュー作成中',
      confirm: '登録中',
      paused: '一時停止',
      done: '完了',
      duplicate: '登録済み',
      error: '失敗',
    },
    left: {
      seconds: '残り {{seconds}} 秒',
      minutes: '残り {{minutes}} 分',
      hours: '残り {{hours}} 時間 {{minutes}} 分',
    },
    reason: {
      network: 'インターネット接続が切れたため、アップロードできませんでした。',
      storage: '写真の保存先にアップロードできませんでした。もう一度お試しください。',
      type: 'アップロードできない形式です。写真は JPEG、PNG、WebP、HEIC、AVIF、動画は MP4、MOV、WebM に対応しています。',
      photoSize: '写真は 200MB までアップロードできます。',
      videoSize: '動画は 4GB までアップロードできます。',
      empty: '内容のないファイルです。',
      unreadable: 'ファイルを読み取れませんでした。もう一度選択してください。',
    },
    pause: '一時停止',
    resume: '再開',
    cancel: 'キャンセル',
    retry: '再アップロード',
  },
}
