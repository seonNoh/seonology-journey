import type * as ko from '../ko/share'

export const share: typeof ko.share = {
  share: {
    title: '共有リンク',
    intro: 'リンクを受け取った人は、ログインせずに写真を見られます。',
    name: 'タイトル',
    expires: '期間',
    days: '{{count}}日',
    plan: '日程を含める',
    planHint: '宿泊以外のカードのタイトルに書いた内容は、そのまま公開されます。',
    original: '元の写真を許可',
    originalHint: '位置情報を除いた JPEG をダウンロードできます。',
    create: 'リンクを作成',
    creating: '作成中',
    url: 'リンクのURL',
    copy: 'コピー',
    copied: 'URLをコピーしました。',
    copyFailed: 'コピーできませんでした。URLを直接コピーしてください。',
    once: 'この画面を閉じると、URLは二度と表示できません。',
    noUrl: 'URLを取得できませんでした。下のリンクを停止してから、もう一度作成してください。',
    active: '利用中のリンク',
    none: '利用中のリンクはありません。',
    until: '{{at}}まで',
    views: '閲覧{{count}}回',
    stop: '停止',
    stopLabel: '停止: {{title}}',
    stopTitle: 'リンクを停止しますか？',
    stopMessage:
      'リンクはすぐに開けなくなります。すでに開いている画面の写真は、最大15分間表示されることがあります。',
    stopped: 'リンクを停止しました。',
  },
}
