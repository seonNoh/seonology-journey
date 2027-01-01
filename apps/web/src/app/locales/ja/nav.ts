import type * as ko from '../ko/nav'

export const nav: typeof ko.nav = {
  nav: {
    main: 'メインメニュー',
    home: 'ホーム',
    plan: 'プラン',
    guide: '周辺マップ',
    gallery: 'ギャラリー',
    settings: '設定・連携',
    camera: '撮影',
    today: '今日',
    trips: '旅行',
    photos: '写真',
    preferences: '設定',
    places: '場所',
    ledger: '家計簿',
    household: '家計の状況',
    skip: '本文へスキップ',
    profile: 'プロフィール',
  },
  capture: {
    open: '記録する',
    camera: '写真を撮る',
    photos: '写真をアップロード',
    receipt: 'レシートを撮る',
    expense: '支出を入力',
    place: '場所を記録',
  },
  sync: {
    pending: '送信待ち',
    sending: '送信中',
    attention: '要確認',
  },
  discard: {
    title: '保存せずに閉じますか？',
    message: '入力した内容は失われます。',
    confirm: '保存せずに閉じる',
    cancel: '入力を続ける',
  },
}
