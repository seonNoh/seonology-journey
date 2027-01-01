import type * as ko from '../ko/errors'

export const errors: typeof ko.errors = {
  error: {
    VERSION_CONFLICT: '他の端末で先に更新されました。',
    UNAUTHORIZED: 'ログインの有効期限が切れました。もう一度ログインしてください。',
    FORBIDDEN: '権限がありません。',
    NOT_FOUND: '見つかりません。',
    VALIDATION_FAILED: '入力内容を確認してください。',
    PROVIDER_UNAVAILABLE: '外部サービスに接続できません。',
    RATE_LIMITED: '利用上限に達しました。しばらくしてからお試しください。',
    INTERNAL: 'サーバーで問題が発生しました。',
    NETWORK: 'サーバーに接続できません。インターネット接続を確認してください。',
    CURSOR_EXPIRED: '長い間接続されていなかったため、最新の内容を読み込み直します。',
    IDEMPOTENCY_MISMATCH: '送信済みのリクエストと内容が異なります。もう一度保存してください。',
    NOT_IMPLEMENTED: 'まだ利用できない機能です。',
    conflict: {
      card: '他の端末で先に更新されたカードです。',
      trip: '他の端末で先に更新された旅程です。',
      day: '他の端末で先に更新された日程です。',
      media: '他の端末で先に更新された写真です。',
      expense: '他の端末で先に更新された支出です。',
      checklist: '他の端末で先に更新されたチェックリストです。',
      settings: '他の端末で先に更新された設定です。',
      transaction: '他の端末で先に更新された取引です。',
      receipt: '他の端末で先に更新されたレシートです。',
      budget: '他の端末で先に更新された予算です。',
      account: '他の端末で先に更新された口座です。',
      category: '他の端末で先に更新されたカテゴリです。',
      rule: '他の端末で先に更新された分類ルールです。',
      household: '他の端末で先に更新された世帯設定です。',
    },
  },
}
