package ledger

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
)

const (
	codeDailyTransport = "transport.daily"
	stationNameLimit   = 100
	maxTransitCode     = 255
	maxTransitRegion   = 3
	maxTransitSerial   = 1<<16 - 1
)

// transitPurchase는 물건을 산 기록의 처리 코드이다. 나머지는 전철과 버스이다.
var transitPurchase = []int{0x46, 0x4B, 0xC6, 0xCB}

var cardNumber = regexp.MustCompile(`^[0-9A-F]{16}$`)

// addTransit은 교통카드 기록의 중복 키와 저장할 값을 넣는다.
//
// 두 사람이 같은 카드를 읽어도 한 번만 저장하도록 중복 키에 소유자를 넣지 않는다. 키를 바꾼 뒤에도 먼저 저장한 기록을 찾도록
// 이전 키로 만든 값도 함께 넣는다. 카드 번호는 이 함수가 끝나면 남지 않는다.
func (c *Captures) addTransit(capture *NewCapture, use TransitUse) error {
	card := strings.ToUpper(use.CardID.Reveal())
	switch {
	case !cardNumber.MatchString(card), use.Serial < 0 || use.Serial > maxTransitSerial, use.Process < 0 || use.Process > maxTransitCode,
		use.BalanceMinor < 0 || use.BalanceMinor > maxMinor, use.From != nil && !use.From.valid(), use.To != nil && !use.To.valid():
		return invalid("교통카드 기록")
	case capture.OccurredOn == nil || !capture.OccurredOn.Valid():
		return invalid("날짜")
	case capture.Kind != CapturePayment && capture.Kind != CaptureCharge, capture.Amount == nil:
		return invalid("교통카드 기록")
	}
	if c.Hasher == nil {
		return ErrNotReady
	}
	keys, err := c.Hasher.Hashes(secret.TransitCard, []byte(card), []byte(*capture.OccurredOn), []byte(strconv.Itoa(use.Serial)),
		[]byte(strconv.FormatInt(use.BalanceMinor, 10)))
	if err != nil {
		return err
	}
	capture.DedupKeys = keys
	capture.OccurredAt = nil // 카드에는 날짜만 남는다
	capture.Detail = CaptureDetail{From: use.From, To: use.To, Process: &use.Process, BalanceMinor: &use.BalanceMinor}
	return nil
}

// ride는 확인하지 않고 대중교통으로 저장하는 전철과 버스 이용인지 확인한다.
func (c StoredCapture) ride() bool {
	return c.Source == CaptureNFC && c.Kind == CapturePayment && c.Detail.Process != nil && !slices.Contains(transitPurchase, *c.Detail.Process)
}

func (c TransitCode) valid() bool {
	return c.Region >= 0 && c.Region <= maxTransitRegion && c.Line >= 0 && c.Line <= maxTransitCode && c.Station >= 0 && c.Station <= maxTransitCode
}

func (c *Captures) ListStations(ctx context.Context, userSub string) ([]TransitStation, error) {
	return c.Repo.TransitStations(ctx, userSub)
}

// PutStation의 이름은 두 사람이 함께 쓴다. 그 역이 있는 기록도 새 이름으로 다시 동기화된다.
func (c *Captures) PutStation(ctx context.Context, userSub string, code TransitCode, name string) (TransitStation, error) {
	if !code.valid() {
		return TransitStation{}, invalid("역 번호")
	}
	name, err := text(name, "역 이름", stationNameLimit)
	if err != nil {
		return TransitStation{}, err
	}
	station := TransitStation{TransitCode: code, Name: &name}
	err = c.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error { return c.Repo.SaveTransitStation(ctx, userSub, station) })
	return station, err
}
