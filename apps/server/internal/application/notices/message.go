package notices

import (
	"strconv"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// text는 잠금 화면에 나오는 문구이다. 금액, 가게, 계정의 이름을 넣지 않는다.
type text struct{ title, body string }

// messages는 종류마다 한국어와 일본어 문구이다. 여기에 없는 종류의 알림은 저장하지 않는다.
var messages = map[Kind]map[string]text{
	KindBudgetThreshold: {
		"ko": {"예산 알림", "예산을 많이 쓴 분류가 있습니다."},
		"ja": {"予算のお知らせ", "予算を多く使ったカテゴリがあります。"},
	},
	KindBudgetForecast: {
		"ko": {"예산 알림", "이번 달 지출이 예산을 넘을 것으로 보입니다."},
		"ja": {"予算のお知らせ", "今月の支出が予算を超える見込みです。"},
	},
	KindRecurringDue: {
		"ko": {"정기 지출", "곧 나갈 정기 지출이 있습니다."},
		"ja": {"定期支出", "まもなく引き落とされる定期支出があります。"},
	},
	KindCardStatementDue: {
		"ko": {"카드 대금", "카드 대금 출금일이 다가옵니다."},
		"ja": {"カードの支払い", "カードの引き落とし日が近づいています。"},
	},
	KindWarrantyExpiring: {
		"ko": {"보증 기간", "보증 기간이 곧 끝나는 물건이 있습니다."},
		"ja": {"保証期間", "保証期間がまもなく終わる商品があります。"},
	},
	KindTripDailySpend: {
		"ko": {"여행 지출", "오늘 여행 지출이 하루 권장액을 넘었습니다."},
		"ja": {"旅行の支出", "今日の旅行支出が1日の目安を超えました。"},
	},
	KindReviewCaptures: {
		"ko": {"확인할 결제", "확인하지 않은 결제가 쌓였습니다."},
		"ja": {"確認待ちの決済", "確認していない決済がたまっています。"},
	},
	KindAutoConfirmed: {
		"ko": {"자동 저장", "결제를 가계부에 저장했습니다. 되돌릴 수 있습니다."},
		"ja": {"自動保存", "決済を家計簿に保存しました。取り消すことができます。"},
	},
	KindWeeklySummary: {
		"ko": {"주간 요약", "이번 주 가계부를 정리했습니다."},
		"ja": {"週間まとめ", "今週の家計簿をまとめました。"},
	},
	KindMonthlyReport: {
		"ko": {"월말 보고", "지난달 가계 보고가 준비되었습니다."},
		"ja": {"月次レポート", "先月の家計レポートができました。"},
	},
}

// message는 알림 한 건이나 한 묶음의 푸시이다. 종류와 링크가 모두 같은 묶음은 그 화면을 연다.
func message(locale string, notices []Saved) ports.PushMessage {
	if locale != "ja" {
		locale = "ko"
	}
	first := notices[0]
	kind, link := first.Kind, first.Link
	for _, notice := range notices[1:] {
		if notice.Kind != kind {
			kind = KindDigest
		}
		if notice.Link != link {
			link = ""
		}
	}
	data := map[string]string{"kind": string(kind)}
	if link != "" {
		data["link"] = link
	}
	if len(notices) == 1 {
		data["notification_id"] = first.ID.String()
		shown := messages[kind][locale]
		return ports.PushMessage{Title: shown.title, Body: shown.body, Data: data}
	}
	count := strconv.Itoa(len(notices))
	data["count"] = count
	shown := map[string]text{"ko": {"여정 소식", "새 알림이 " + count + "건 있습니다."}, "ja": {"お知らせ", "新しいお知らせが" + count + "件あります。"}}[locale]
	if kind != KindDigest {
		shown.title = messages[kind][locale].title
	}
	return ports.PushMessage{Title: shown.title, Body: shown.body, Data: data}
}
