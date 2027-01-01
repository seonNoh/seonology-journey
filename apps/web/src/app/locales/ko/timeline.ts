/** 지난 기록 가져오기의 문구 */
export const timeline = {
  timeline: {
    title: '지난 기록 가져오기',
    intro:
      '휴대폰의 Google 지도 타임라인에서 내보낸 Timeline.json으로 지난 방문을 한 번에 기록합니다.',
    privacy: {
      local: '파일은 이 브라우저에서만 읽고 서버로 보내지 않습니다.',
      sent: '고른 연도의 방문 시각, 위치, 장소 번호, 확률만 보냅니다.',
      excluded: '집과 직장, 그 주변 200m, 기록 제외 구역의 방문은 보내지 않습니다.',
    },
    zones: '기록 제외 구역 {{count}}곳을 적용합니다.',
    noZones: '등록한 기록 제외 구역이 없습니다.',
    zonesLink: '구역 설정',
    pick: 'Timeline.json 선택',
    pickOther: '다른 파일 선택',
    reading: '파일을 읽는 중',
    empty: '가져올 방문이 없습니다',
    problem: {
      unreadable: '파일을 읽을 수 없습니다. 내보낸 Timeline.json인지 확인해 주세요.',
      unsupported:
        '지원하지 않는 형식입니다. 안드로이드의 Google 지도에서 내보낸 Timeline.json을 선택해 주세요.',
      zones: '기록 제외 구역을 확인하지 못해 파일을 읽지 않았습니다. 잠시 뒤 다시 시도해 주세요.',
      send: '보내지 못했습니다. 다시 시도해 주세요.',
    },
    years: '가져올 연도',
    year: '{{year}}년',
    include: '{{year}}년 포함',
    all: '모두 선택',
    none: '모두 해제',
    count: '{{count}}건',
    send: '{{count}}건 가져오기',
    sending: '방문 보내기',
    sent: '{{total}}건 중 {{done}}건',
    resume: '이어서 보내기',
    done: '지난 기록을 가져왔습니다',
    result: {
      created: '추가',
      duplicates: '중복',
      skipped: '제외',
    },
    openPlaces: '장소에서 보기',
    skippedTitle: '제외한 방문',
    skipped: {
      home_work: '집과 직장',
      near_home: '집과 직장 주변 200m',
      private_zone: '기록 제외 구역',
      short: '10분 미만',
      unlikely: '확률 50% 미만',
      broken: '날짜나 위치를 읽을 수 없음',
    },
  },
}
