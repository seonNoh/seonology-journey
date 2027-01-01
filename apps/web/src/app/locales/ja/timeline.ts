import type * as ko from '../ko/timeline'

export const timeline: typeof ko.timeline = {
  timeline: {
    title: '過去の記録を取り込む',
    intro:
      'スマートフォンのGoogleマップのタイムラインから書き出したTimeline.jsonで、過去の訪問をまとめて記録します。',
    privacy: {
      local: 'ファイルはこのブラウザ内だけで読み取り、サーバーには送りません。',
      sent: '選んだ年の訪問時刻、位置、場所の番号、確率だけを送ります。',
      excluded: '自宅と職場、その周辺200m、記録しない場所での訪問は送りません。',
    },
    zones: '記録しない場所{{count}}か所を適用します。',
    noZones: '記録しない場所は登録されていません。',
    zonesLink: '場所の設定',
    pick: 'Timeline.jsonを選ぶ',
    pickOther: '別のファイルを選ぶ',
    reading: 'ファイルを読み取り中',
    empty: '取り込める訪問がありません',
    problem: {
      unreadable: 'ファイルを読み取れません。書き出したTimeline.jsonかどうかを確認してください。',
      unsupported:
        '対応していない形式です。AndroidのGoogleマップから書き出したTimeline.jsonを選んでください。',
      zones:
        '記録しない場所を確認できなかったため、ファイルを読み取りませんでした。しばらくしてからもう一度お試しください。',
      send: '送信できませんでした。もう一度お試しください。',
    },
    years: '取り込む年',
    year: '{{year}}年',
    include: '{{year}}年を含める',
    all: 'すべて選択',
    none: 'すべて解除',
    count: '{{count}}件',
    send: '{{count}}件を取り込む',
    sending: '訪問の送信',
    sent: '{{total}}件中{{done}}件',
    resume: '続きを送る',
    done: '過去の記録を取り込みました',
    result: {
      created: '追加',
      duplicates: '重複',
      skipped: '除外',
    },
    openPlaces: '場所で見る',
    skippedTitle: '除外した訪問',
    skipped: {
      home_work: '自宅と職場',
      near_home: '自宅と職場の周辺200m',
      private_zone: '記録しない場所',
      short: '10分未満',
      unlikely: '確率50%未満',
      broken: '日時や位置を読み取れない',
    },
  },
}
