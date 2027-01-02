import type * as ko from '../ko/download'

export const download: typeof ko.download = {
  download: {
    title: 'オリジナルをダウンロード',
    introSave: 'オリジナルを1つのzipファイルに保存します。',
    introServer: 'オリジナルをzipファイルでダウンロードします。2GBを超えるとファイルが分かれます。',
    file: 'オリジナルファイルをダウンロード',
    save: 'zipで保存',
    server: 'サーバーからzipを受け取る',
    asking: 'ダウンロード用のURLを準備しています。',
    preparing: '写真の一覧を確認しています。',
    saving: '保存中',
    files: '{{done}} / {{total}} 件',
    keepOpen: '保存が終わるまでこの画面を閉じないでください。',
    stop: '中止',
    stopped: '保存を中止しました。作成中のzipファイルは保存されていません。',
    closeMessage: 'これまでに受信したオリジナルは保存されません。',
    saved: 'オリジナル {{count}} 件（{{size}}）を保存しました。',
    skipped: 'サーバーにオリジナルがない {{count}} 件は除外しました。',
    linksReady: 'ファイルを押すとダウンロードが始まります。',
    linksExpire: 'このURLは1時間有効です。',
    fileInfo: '{{count}} 件 · {{size}}',
    failure: {
      network: 'インターネット接続が切れたため、ダウンロードできませんでした。',
      space: '保存先の空き容量が足りません。',
      absent: 'ダウンロードできるオリジナルがありません。',
      expired: 'URLの有効期限が切れました。もう一度お試しください。',
      failed: 'ダウンロードできませんでした。もう一度お試しください。',
    },
  },
}
