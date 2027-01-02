package ledger_test

import (
	"context"
	"testing"
	"time"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// 이 파일의 시험은 JOURNEY_LEDGER_TEST_DSN이 있을 때만 실행한다.

func (f txFixture) one(user string, id domain.ID) app.Transaction {
	f.Helper()
	tx, err := f.service.GetTransaction(f.ctx, user, id)
	return check(f, tx, err)
}

func (f txFixture) version(table string, id domain.ID) int64 {
	f.Helper()
	return f.number("SELECT version FROM "+table+" WHERE id=$1", id)
}

// 계정의 공개 범위를 좁히면 앞으로 만들 정기 지출, 상대의 알림, 상대의 기기에 남은 계정 ID와 할부 조건까지 함께 가린다.
func TestAccountTurnsHidden(t *testing.T) {
	for _, visibility := range []app.Visibility{app.VisibilityPrivate, app.VisibilityBalanceOnly} {
		t.Run(string(visibility), func(t *testing.T) {
			f := openPlans(t)
			card, bank := f.card(), f.account(subA, app.AccountInput{Name: "은행", Kind: app.AccountBank})
			f.exec("UPDATE ledger_accounts SET owner_sub=$2 WHERE id=$1", card.ID, subA)
			rule := func(from domain.ID, to *domain.ID) domain.ID {
				in := app.RecurringRuleInput{ID: freshID(t), Name: "규칙", Type: app.TypeExpense, RRule: "FREQ=MONTHLY;BYMONTHDAY=27", AccountID: from,
					CategoryID: of(f.category("misc")), Amount: money.Money{Minor: 1000, Currency: "JPY"}, Scope: of(app.ScopeShared)}
				if to != nil {
					in.Type, in.ToAccountID, in.CategoryID = app.TypeTransfer, to, nil
				}
				saved, err := f.plans.CreateRecurring(f.ctx, subA, in)
				return check(f, saved, err).ID
			}
			own, other, incoming := rule(card.ID, nil), rule(bank.ID, nil), rule(bank.ID, &card.ID)
			goal, err := f.plans.CreateGoal(f.ctx, subA, app.SavingsGoalInput{ID: freshID(t), Name: "목표", Target: money.Money{Minor: 1000, Currency: "JPY"}, AccountID: &card.ID})
			check(t, goal, err)
			bought := f.spend(subA, card.ID, 10000, "2026-12-20", func(in *app.TransactionInput) {
				in.Installment = &app.Installment{Count: 3, FeeMinor: 300, FirstDue: "2027-02-10"}
			})
			f.run(app.StatementsJob)
			var bill domain.ID
			check(f, 0, f.store.DB(f.ctx).QueryRow(f.ctx, "SELECT id FROM card_statements WHERE account_id=$1 LIMIT 1", card.ID).Scan(&bill))
			for _, user := range []string{subA, subB} {
				for _, key := range [][2]string{{"recurring_due", own.String()}, {"recurring_due", other.String()}, {"card_statement_due", bill.String()}} {
					f.exec("INSERT INTO notifications (id,user_sub,kind,dedup_key,params) VALUES ($1,$2,$3,$3||':'||$4||':2027-01-27','{\"amount_minor\":\"1000\"}')",
						freshID(t), user, key[0], key[1])
				}
			}
			if seen := f.one(subB, bought.ID); seen.Installment == nil || seen.HiddenInstallment {
				t.Fatal("공개 카드의 할부가 상대에게 보이지 않음")
			}
			before := map[string]int64{"goal": f.version("savings_goals", goal.ID), "incoming": f.version("recurring_rules", incoming),
				"other": f.version("recurring_rules", other), "bought": f.version("ledger_transactions", bought.ID)}

			account := check(f, must(f.repo.AccountsByID(f.ctx, subA, []domain.ID{card.ID})), nil)[card.ID]
			saved, err := f.service.PatchAccount(f.ctx, subA, card.ID, app.AccountPatch{Version: account.Version, Visibility: &visibility})
			check(t, saved, err)

			if n := f.number("SELECT count(*) FROM recurring_rules WHERE id=$1 AND scope='personal' AND visible_to=$2", own, subA); n != 1 {
				t.Error("가린 계정의 정기 지출이 공동 지출로 남음")
			}
			if n := f.number("SELECT count(*) FROM recurring_rules WHERE id=$1 AND scope='shared'", other); n != 1 || f.version("recurring_rules", other) != before["other"] {
				t.Error("다른 계정의 정기 지출을 바꿈")
			}
			for user, want := range map[string]int64{subA: 3, subB: 1} {
				if n := f.number("SELECT count(*) FROM notifications WHERE user_sub=$1", user); n != want {
					t.Errorf("%s의 알림 %d건, 기대 %d건", user, n, want)
				}
			}
			for name, now := range map[string]int64{"goal": f.version("savings_goals", goal.ID), "incoming": f.version("recurring_rules", incoming), "bought": f.version("ledger_transactions", bought.ID)} {
				if now != before[name]+1 {
					t.Errorf("%s의 version %d, 기대 %d", name, now, before[name]+1)
				}
			}
			// 다음 회차도 상대에게 보이지 않는다.
			f.on("2027-01-27")
			f.run(app.RecurringJob)
			if n := f.number("SELECT count(*) FROM ledger_transactions WHERE recurring_id=$1 AND visibility='private' AND visible_to=$2", own, subA); n != 1 {
				t.Error("새 회차가 상대에게 보임")
			}

			hidden, mine := f.one(subB, bought.ID), f.one(subA, bought.ID)
			if hidden.Installment != nil || !hidden.HiddenInstallment || mine.Installment == nil || mine.Installment.FeeMinor != 300 {
				t.Errorf("상대 %+v, 나 %+v", hidden.Installment, mine.Installment)
			}
			// 상대가 날짜를 고쳐도 회차는 저장된 조건으로 다시 계산하고 응답에는 넣지 않는다.
			at := hidden.OccurredAt.Add(24 * time.Hour)
			if moved := f.patch(subB, hidden, app.TransactionPatch{OccurredAt: &at}); moved.Installment != nil {
				t.Error("응답에 가린 할부의 조건이 있음")
			}
			if n := f.number("SELECT count(*) FROM installment_charges h INNER JOIN installment_plans q ON q.id=h.plan_id WHERE q.fee_minor=300 AND q.count=3"); n != 3 {
				t.Errorf("회차 %d건", n)
			}
		})
	}
}

// 구매의 취소와 삭제를 수수료에도 적용하고, 사람이 지운 수수료는 다시 만들지 않는다.
func TestInstallmentFeeStore(t *testing.T) {
	setup := func(t *testing.T) (*planFixture, app.Transaction, domain.ID) {
		f := openPlans(t)
		card := f.card()
		tx := f.spend(subA, card.ID, 10000, "2026-12-20", func(in *app.TransactionInput) {
			in.Installment = &app.Installment{Count: 3, FeeMinor: 300, FirstDue: "2027-02-10"}
		})
		f.on("2027-03-10")
		f.run(app.StatementsJob)
		return f, tx, card.ID
	}
	fees := func(f *planFixture, tx app.Transaction, count, minor int64) {
		f.Helper()
		where := " FROM ledger_transactions WHERE id<>$1 AND deleted_at IS NULL AND status<>'voided'"
		if n, sum := f.number("SELECT count(*)"+where, tx.ID), f.number("SELECT coalesce(sum(total_minor),0)"+where, tx.ID); n != count || sum != minor {
			f.Fatalf("수수료 %d건 %d, 기대 %d건 %d", n, sum, count, minor)
		}
	}
	t.Run("취소", func(t *testing.T) {
		f, tx, card := setup(t)
		fees(f, tx, 2, 200)
		tx = f.patch(subA, f.one(subA, tx.ID), app.TransactionPatch{Status: of(app.StatusVoided)})
		f.run(app.StatementsJob)
		fees(f, tx, 0, 0)
		if balance := f.balance(subA, card); balance != 0 {
			t.Errorf("잔액 %d", balance)
		}
		tx = f.patch(subA, tx, app.TransactionPatch{Status: of(app.StatusPosted)})
		f.run(app.StatementsJob)
		fees(f, tx, 2, 200)
		f.balanced()
	})
	t.Run("삭제", func(t *testing.T) {
		f, tx, card := setup(t)
		first := f.repoPlan(tx.ID).Charges[0].FeeTransactionID
		check(f, 0, f.service.Delete(f.ctx, subA, *first)) // 사람이 먼저 지운 수수료는 되살리지 않는다
		check(f, 0, f.service.Delete(f.ctx, subA, tx.ID))
		fees(f, tx, 0, 0)
		f.run(app.StatementsJob)
		result, err := f.service.BatchTransactions(f.ctx, subA, app.BatchRequest{Action: app.BatchRestore,
			Items: []app.VersionedID{{ID: tx.ID, Version: int(f.version("ledger_transactions", tx.ID))}}})
		if check(f, result, err); len(result.Succeeded) != 1 {
			t.Fatalf("되살리기 %+v", result)
		}
		f.run(app.StatementsJob)
		fees(f, tx, 1, 100)
		if balance := f.balance(subA, card); balance != -10100 {
			t.Errorf("잔액 %d", balance)
		}
		if plan := f.repoPlan(tx.ID); plan.FeeMinor != 200 || plan.Charges[0].FeeState != app.FeeDropped || plan.Charges[1].FeeState != app.FeeOpen {
			t.Errorf("할부 %+v", plan)
		}
	})
	t.Run("지운 수수료", func(t *testing.T) {
		f, tx, _ := setup(t)
		check(f, 0, f.service.Delete(f.ctx, subA, *f.repoPlan(tx.ID).Charges[0].FeeTransactionID))
		before := f.version("ledger_transactions", tx.ID)
		f.run(app.StatementsJob)
		if now := f.version("ledger_transactions", tx.ID); now != before+1 || f.one(subA, tx.ID).Installment.FeeMinor != 200 {
			t.Errorf("구매의 version %d, 기대 %d", now, before+1)
		}
		f.run(app.StatementsJob) // 다시 실행해도 그대로이다
		if plan := f.repoPlan(tx.ID); plan.FeeMinor != 200 {
			t.Errorf("할부의 수수료 %d", plan.FeeMinor)
		}
		at := tx.OccurredAt.Add(-24 * time.Hour)
		f.patch(subA, f.one(subA, tx.ID), app.TransactionPatch{OccurredAt: &at})
		f.on("2027-04-10")
		f.run(app.StatementsJob)
		fees(f, tx, 2, 200)
		if sum := f.number("SELECT sum(fee_minor) FROM installment_charges"); sum != 200 {
			t.Errorf("회차의 수수료 %d", sum)
		}
	})
}

func (f *planFixture) repoPlan(id domain.ID) app.InstallmentPlan {
	f.Helper()
	plan, err := f.repo.InstallmentPlan(f.ctx, id)
	return *check(f, plan, err)
}

func (f *captureFixture) row(kind app.CaptureKind, account domain.ID, minor int64, merchant string) app.NewCapture {
	id := freshID(f)
	return app.NewCapture{ID: id, Source: app.CaptureCSV, Kind: kind, AccountID: &account, Amount: &money.Money{Minor: minor, Currency: "JPY"},
		MerchantText: &merchant, OccurredOn: of(domain.Date("2026-05-10")), DedupKeys: [][]byte{secret.Digest(id.String())}}
}

func (f *captureFixture) importRow(row app.NewCapture) app.Capture {
	f.Helper()
	batch, err := f.captures.SaveCaptures(f.ctx, subA, []app.NewCapture{row})
	check(f, batch, err)
	f.run()
	got, err := f.captures.GetCapture(f.ctx, subA, row.ID)
	return check(f, got, err)
}

// 은행의 입금과 카드 대금 출금은 거래를 만들지 않고, 같은 계정에서 같은 방향으로 움직인 거래만 후보로 보인다.
func TestBankCaptureStore(t *testing.T) {
	f := openCaptures(t)
	bank := f.account(subA, app.AccountInput{Name: "은행", Kind: app.AccountBank})
	other := f.account(subA, app.AccountInput{Name: "다른 은행", Kind: app.AccountBank})
	move := func(from, to domain.ID, minor int64, edit func(*app.TransactionInput)) app.Transaction {
		in := txInput(t, app.TypeTransfer, minor, "JPY")
		in.Entries = []app.EntryInput{{AccountID: from, AmountMinor: -minor}, {AccountID: to, AmountMinor: minor}}
		if edit != nil {
			edit(&in)
		}
		return f.create(subA, in)
	}
	waiting := func(got app.Capture, want ...domain.ID) {
		t.Helper()
		if got.State != app.CaptureWaiting || got.TransactionID != nil || len(got.Candidates) != len(want) {
			t.Fatalf("상태 %s, 거래 %v, 후보 %+v", got.State, got.TransactionID, got.Candidates)
		}
		for i, id := range want {
			if got.Candidates[i].TransactionID != id {
				t.Errorf("%d번째 후보 %s", i, got.Candidates[i].TransactionID)
			}
		}
	}

	waiting(f.importRow(f.row(app.CaptureRefund, bank.ID, 250000, "급여")))
	salary := txInput(t, app.TypeIncome, 260000, "JPY")
	salary.AccountID = &bank.ID
	paid := f.create(subA, salary)
	waiting(f.importRow(f.row(app.CaptureRefund, bank.ID, 260000, "급여")), paid.ID)
	moved := move(other.ID, bank.ID, 30000, nil)
	move(bank.ID, other.ID, 30000, nil)
	waiting(f.importRow(f.row(app.CaptureRefund, bank.ID, 30000, "이체")), moved.ID)
	sent := move(bank.ID, f.card.ID, 50000, nil)
	waiting(f.importRow(f.row(app.CapturePayment, bank.ID, 50000, "코우자후리카에")), sent.ID)

	// 카드 대금은 청구액이 같고 이 은행에서 나가는 카드만 본다. 청구액을 모르면 예상 금액과 비교한다.
	bill := func(id domain.ID, due string, billed *int64) {
		f.exec("INSERT INTO card_statements (id,account_id,period_end,due_on,billed_minor) VALUES ($1,$2,$3::date-20,$3::date,$4)", id, f.card.ID, due, billed)
	}
	statement := freshID(t)
	bill(statement, "2026-05-10", of(int64(70000)))
	waiting(f.importRow(f.row(app.CapturePayment, bank.ID, 70000, "코우자후리카에")))
	f.exec("UPDATE card_statements SET billed_minor=NULL WHERE id=$1", statement)
	spent := txInput(t, app.TypeExpense, 80000, "JPY")
	spent.AccountID = &f.card.ID
	f.exec("UPDATE ledger_entries SET statement_id=$1 WHERE transaction_id=$2", statement, f.create(subA, spent).ID)
	waiting(f.importRow(f.row(app.CapturePayment, bank.ID, 80000, "코우자후리카에")))
	f.exec("UPDATE ledger_accounts SET settle_account_id=$2 WHERE id=$1", f.card.ID, other.ID)
	if got := f.importRow(f.row(app.CapturePayment, bank.ID, 80000, "코우자후리카에")); got.TransactionID == nil {
		t.Error("다른 은행에서 나가는 카드 대금으로 판정함")
	}
	waiting(f.importRow(f.row(app.CapturePayment, other.ID, 80000, "코우자후리카에")))

	// 예정 이체는 방향이 같으면 같은 계정으로 보고, 연결하면 두 계정의 금액을 실제 금액으로 바꾼다.
	rule := freshID(t)
	f.exec(`INSERT INTO recurring_rules (id,name,type,rrule,account_id,to_account_id,amount_minor,currency,created_by)
		VALUES ($1,'적금','transfer','FREQ=MONTHLY',$2,$3,1000,'JPY',$4)`, rule, bank.ID, other.ID, subA)
	pending := move(bank.ID, other.ID, 1000, func(in *app.TransactionInput) {
		in.Status, in.RecurringID, in.RecurringOn = of(app.StatusPending), &rule, of(domain.Date("2026-05-10"))
	})
	if got := f.importRow(f.row(app.CaptureTransfer, bank.ID, 1080, "적금")); got.State != app.CaptureMatched || got.TransactionID == nil || *got.TransactionID != pending.ID {
		t.Fatalf("예정 이체 %s", got.State)
	}
	if tx := f.one(subA, pending.ID); tx.Status != app.StatusPosted || tx.Total.Minor != 1080 || tx.Entries[0].AmountMinor+tx.Entries[1].AmountMinor != 0 ||
		max(tx.Entries[0].AmountMinor, tx.Entries[1].AmountMinor) != 1080 {
		t.Errorf("확정한 이체 %s %d %+v", tx.Status, tx.Total.Minor, tx.Entries)
	}
	f.balanced()

	// 비공개 지출의 부분 환불은 상대에게 보이지 않는다.
	secretly := txInput(t, app.TypeExpense, 9000, "JPY")
	secretly.AccountID, secretly.MerchantName, secretly.Visibility = &f.card.ID, of("보석 가게"), of(app.VisibilityPrivate)
	f.create(subA, secretly)
	for merchant, want := range map[string]app.Visibility{"보석 가게": app.VisibilityPrivate, "서점": app.VisibilityShared} {
		got := f.importRow(f.row(app.CaptureRefund, f.card.ID, 1200, merchant))
		if got.TransactionID == nil {
			t.Fatalf("%s 환불의 거래가 없음", merchant)
		}
		if tx := f.one(subA, *got.TransactionID); tx.Type != app.TypeRefund || tx.Visibility != want {
			t.Errorf("%s: %s %s", merchant, tx.Type, tx.Visibility)
		}
	}
}

// 확인함의 처리나 직접 입력이 끝나기 전에 같은 금액의 명세서를 처리해도 거래는 하나이다.
func TestSameAmountRunsInOrder(t *testing.T) {
	at := time.Date(2026, 5, 10, 3, 0, 0, 0, time.UTC)
	for name, first := range map[string]func(context.Context, *captureFixture) error{
		"확인함": func(ctx context.Context, f *captureFixture) error {
			var id domain.ID
			var version int
			if err := f.store.DB(ctx).QueryRow(ctx, "SELECT id,version FROM ledger_captures WHERE source='notification'").Scan(&id, &version); err != nil {
				return err
			}
			_, err := f.captures.ResolveCapture(ctx, subA, id, app.CaptureResolution{Version: version, Action: app.CaptureAccept})
			return err
		},
		"직접 입력": func(ctx context.Context, f *captureFixture) error {
			in := txInput(t, app.TypeExpense, 1200, "JPY")
			in.AccountID, in.MerchantName = &f.card.ID, of("시험 상점")
			_, err := f.service.CreateTransaction(ctx, subA, in)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := openCaptures(t)
			if name == "확인함" {
				batch, err := f.captures.CreateCaptures(f.ctx, subA, []app.CaptureInput{f.notice(1200, "JPY", at)})
				check(t, batch, err)
				f.run()
			}
			row := f.row(app.CapturePayment, f.card.ID, 1200, "시험 상점")
			batch, err := f.captures.SaveCaptures(f.ctx, subA, []app.NewCapture{row})
			check(t, batch, err)

			matched := make(chan error, 1)
			err = f.store.WithinTx(f.ctx, func(ctx context.Context) error {
				if err := first(ctx, f); err != nil {
					return err
				}
				go func() { matched <- f.captures.MatchCapture(f.ctx, subA, row.ID) }()
				// 연결이 금액의 잠금을 기다리는지 확인한다. 기다리지 않으면 여기에서 끝난다.
				for range 200 {
					var blocked bool
					if err := f.store.DB(f.ctx).QueryRow(f.ctx, "SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype='advisory' AND NOT granted)").Scan(&blocked); err != nil || blocked {
						return err
					}
					select {
					case err := <-matched:
						matched <- err
						t.Error("먼저 시작한 처리가 끝나기 전에 연결함")
						return err
					case <-time.After(25 * time.Millisecond):
					}
				}
				t.Error("연결이 시작되지 않음")
				return nil
			})
			check(t, 0, err)
			check(t, 0, <-matched)
			if n := f.number("SELECT count(*) FROM ledger_transactions WHERE deleted_at IS NULL"); n != 1 {
				t.Errorf("거래 %d건", n)
			}
			if got := one(f, row.ID); got.State != app.CaptureMatched || got.TransactionID == nil {
				t.Errorf("명세서 %s", got.State)
			}
		})
	}
}

// 저장 지점은 자동 연결이 바꾼 것만 되돌린다. 되돌리지 않으면 결제의 저장까지 모두 실패한다.
func TestSavepoint(t *testing.T) {
	f := openTx(t)
	if f.store.Savepoint(f.ctx, func(context.Context) error { return nil }) == nil {
		t.Error("트랜잭션 밖의 저장 지점을 허용함")
	}
	err := f.store.WithinTx(f.ctx, func(ctx context.Context) error {
		if _, err := f.store.DB(ctx).Exec(ctx, "UPDATE users SET display_name='바깥' WHERE sub=$1", subA); err != nil {
			return err
		}
		err := f.store.Savepoint(ctx, func(ctx context.Context) error {
			if _, err := f.store.DB(ctx).Exec(ctx, "UPDATE users SET display_name='안쪽' WHERE sub=$1", subA); err != nil {
				return err
			}
			_, err := f.store.DB(ctx).Exec(ctx, "SELECT 1/0") // DB의 오류로 트랜잭션이 중단된 경우이다
			return err
		})
		if err == nil {
			t.Error("저장 지점이 오류를 버림")
		}
		return nil
	})
	check(t, 0, err)
	if n := f.number("SELECT count(*) FROM users WHERE display_name='바깥'"); n != 1 {
		t.Error("바깥의 변경이 남지 않음")
	}
}

// 같은 파일을 다시 올리면 확정하지 않은 미리 보기만 바꾸고, 확정하면 원본의 보관 기한을 늘린다.
func TestPreviewReplacesPreview(t *testing.T) {
	f := openTx(t)
	card := f.account(subA, app.AccountInput{Name: "카드", Kind: app.AccountCreditCard})
	save := func(user, file string) app.StoredImport {
		value := app.StoredImport{ID: freshID(t), AccountID: card.ID, Encoding: "utf-8", SHA256: []byte(file), Raw: &secret.Sealed{Data: []byte("x"), KeyID: "k"},
			RawExpiresAt: time.Now().Add(24 * time.Hour), State: app.ImportPreviewed}
		check(t, 0, f.repo.SaveImport(f.ctx, user, value))
		return value
	}
	count := func(want int64) {
		t.Helper()
		if n := f.number("SELECT count(*) FROM ledger_imports"); n != want {
			t.Fatalf("명세서 %d건, 기대 %d건", n, want)
		}
	}
	save(subA, "가")
	done := save(subA, "가")
	count(1)
	save(subB, "가")
	save(subA, "나")
	count(3)
	done.RawExpiresAt = time.Now().AddDate(0, 0, 30)
	check(t, 0, f.repo.CommitImport(f.ctx, subA, done))
	save(subA, "가")
	count(4)
	if n := f.number("SELECT count(*) FROM ledger_imports WHERE state='committed' AND raw_expires_at>now()+interval '29 days'"); n != 1 {
		t.Error("확정한 명세서의 보관 기한이 그대로임")
	}
}
