import type * as ko from '../ko/zones'

export const zones: typeof ko.zones = {
  zones: {
    title: '記録しない場所',
    body: 'この範囲内の写真、到着通知、タイムラインからは訪問を記録しません。自分が登録した場所は自分だけに表示されます。',
    empty: '登録した場所はありません。',
    within: '半径{{radius}}',
    add: '場所を追加',
    added: '場所を追加しました。',
    label: '名前',
    labelHint: '例: 自宅',
    point: '位置',
    pointHint: '緯度と経度をカンマで区切って入力するか、現在地を使えます。',
    pointExample: '緯度, 経度',
    invalid: '緯度と経度をカンマで区切って入力してください。',
    here: '現在地を使う',
    locating: '現在地を取得中',
    located: '現在地を取得しました(誤差{{accuracy}})。',
    inaccurate:
      '位置の誤差が半径より大きくなっています。半径を広げるか、緯度と経度を入力してください。',
    geo: {
      denied:
        '位置情報が許可されていません。ブラウザの設定で許可するか、緯度と経度を入力してください。',
      unavailable: '現在地を取得できませんでした。緯度と経度を入力してください。',
    },
    radius: '半径',
    remove: '場所を削除: {{name}}',
    removeTitle: '「{{name}}」を削除しますか?',
    removeBody: '削除すると、この範囲内の訪問も記録します。',
    removed: '場所を削除しました。',
  },
}
