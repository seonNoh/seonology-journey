-- 3단계. 새 가계부를 여는 배포에서 한 번 실행한다.
-- 1, 2단계 동안 기존 화면에서 바뀐 여행 지출과 여행 예산을 처음부터 다시 옮긴다.
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM ledger_transactions WHERE legacy_expense_id IS NULL) THEN
    RAISE EXCEPTION '새 가계부에 직접 입력한 거래가 있어 다시 옮길 수 없음';
  END IF;
END $$;
DELETE FROM ledger_transactions;
DELETE FROM budgets WHERE kind = 'trip';
SELECT journey_backfill_expenses();
INSERT INTO budgets (id, kind, trip_id, amount_minor, currency)
SELECT journey_uuidv7(), 'trip', t.id, b.amount, b.currency
FROM trips t CROSS JOIN LATERAL (VALUES (t.budget_jpy, 'JPY'), (t.budget_krw, 'KRW')) AS b(amount, currency)
WHERE b.amount IS NOT NULL AND b.amount > 0;
