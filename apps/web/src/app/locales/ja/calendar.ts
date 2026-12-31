import type * as ko from '../ko/calendar'

export const calendar: typeof ko.calendar = {
  calendar: {
    title: 'Google カレンダー',
    notConnected: '連携すると、カードが選んだカレンダーに予定とアラームとして同期されます。',
    connect: 'Google カレンダーを連携',
    connecting: 'Google カレンダーを連携中',
    connected: 'Google カレンダーを連携しました。',
    account: '連携中のアカウント',
    target: '対象カレンダー',
    primary: 'メイン',
    sync: '同期',
    syncNow: 'この旅行を今すぐ同期',
    syncAccepted: '同期を開始しました。',
    disconnect: '連携を解除',
    disconnectConfirm: '解除を確定',
    alarmDefaults: '既定のアラーム',
    alarmHint: 'カテゴリごとに開始の何分前に通知するかをカンマ区切りで入力します。',
    denied: 'Google が連携を拒否しました。',
    invalidCallback: '連携の応答が正しくありません。',
    backToSettings: '設定に戻る',
    authorizing: 'Google の認証画面に移動中',
    retargetNote:
      '対象カレンダーを変更すると、以前のカレンダーに作成した Journey の予定は削除され、新しいカレンダーに作り直されます。',
    disconnectNote: '連携を解除すると、Journey が作成した予定はカレンダーからすべて削除されます。',
    disconnected: 'Google カレンダーの連携を解除しました。',
    month: {
      title: 'カレンダー',
      prev: '前の月',
      next: '次の月',
      today: '今月',
      trips: 'この月の旅行',
      empty: 'この月の旅行はありません',
    },
  },
}
