import type * as ko from '../ko/guide'

export const guide: typeof ko.guide = {
  guide: {
    title: '現地ガイド',
    onlyOngoing: '進行中の旅程でのみ使えます。',
    locating: '現在地を取得中',
    briefing: '宿泊のブリーフィング',
    nextDeparture: '次の出発',
    noNext: '残りの移動はありません',
    leaveAt: '出発',
    leaveNow: '今すぐ出発',
    platform: 'ホーム',
    nearby: '周辺の訪問予定',
    noNearby: '範囲内に訪問予定の場所がありません',
    showAddress: '現地語の住所を大きく表示',
    share: '位置情報の共有',
    me: '現在地',
    partnerNoLocation: '相手の位置情報はまだ共有されていません。',
    alertDeparture: '{{title}} 出発 {{time}}',
    alertNearby: '{{title}}まで {{distance}}',
    geo: {
      denied: '位置情報の権限がオフです。ブラウザの設定で許可してください。',
      unavailable: '現在地を取得できませんでした。',
      unsupported: 'この端末は位置情報に対応していません。',
    },
  },
}
