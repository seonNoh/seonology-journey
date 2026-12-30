-- 기존 여행 지출, 여행 예산, 카드 장소의 이관. 여러 번 실행해도 결과가 같다.
CREATE FUNCTION journey_backfill_expenses() RETURNS integer LANGUAGE plpgsql AS $$
DECLARE
  e      record;
  acc    uuid;
  cat    uuid;
  tx     uuid;
  minor  bigint;
  jpy    bigint;
  rate   numeric;
  moved  integer := 0;
BEGIN
  FOR e IN
    SELECT x.*, t.timezone AS trip_tz FROM expenses x JOIN trips t ON t.id = x.trip_id
    WHERE NOT EXISTS (SELECT 1 FROM ledger_transactions l WHERE l.legacy_expense_id = x.id)
    ORDER BY x.spent_at
  LOOP
    SELECT id INTO acc FROM ledger_accounts
    WHERE issuer = 'journey-v3' AND currency = e.currency
      AND kind = CASE e.payment_method WHEN 'cash' THEN 'cash' WHEN 'ic' THEN 'transit_card' ELSE 'credit_card' END;
    IF NOT FOUND THEN
      acc := journey_uuidv7();
      INSERT INTO ledger_accounts (id, name, kind, currency, in_net_worth, issuer, sort_order)
      VALUES (acc,
              CASE e.payment_method WHEN 'cash' THEN '옛 현금' WHEN 'ic' THEN '옛 교통카드' ELSE '옛 카드' END || ' (' || e.currency || ')',
              CASE e.payment_method WHEN 'cash' THEN 'cash' WHEN 'ic' THEN 'transit_card' ELSE 'credit_card' END,
              e.currency, false, 'journey-v3', 9000);
    END IF;
    SELECT id INTO STRICT cat FROM ledger_categories WHERE code = CASE e.category
      WHEN 'meal' THEN 'food.eatout' WHEN 'transport' THEN 'travel.transport' WHEN 'lodging' THEN 'travel.lodging'
      WHEN 'shopping' THEN 'souvenir' ELSE 'misc' END;
    minor := round(e.amount)::bigint;                                -- 기존 통화는 엔과 원뿐
    IF e.currency = 'JPY' THEN
      rate := 1; jpy := minor;
    ELSE
      SELECT 1 / f.rate INTO rate FROM fx_rates f
      WHERE f.base = 'JPY' AND f.quote = e.currency AND f.rate_date <= (e.spent_at AT TIME ZONE e.trip_tz)::date
      ORDER BY f.rate_date DESC LIMIT 1;
      CONTINUE WHEN rate IS NULL;                                    -- 환율을 받은 뒤 다시 실행하면 옮겨진다
      jpy := round(minor * rate)::bigint;
    END IF;
    tx := journey_uuidv7();
    INSERT INTO ledger_transactions (id, type, status, review_state, occurred_at, occurred_tz, booked_on, total_minor, currency,
                                     base_minor_jpy, merchant_text, trip_id, day_id, card_id, scope, note, legacy_expense_id, created_by)
    VALUES (tx, 'expense', 'posted', CASE WHEN e.category = 'shopping' THEN 'needs_review' ELSE 'confirmed' END,
            e.spent_at, e.trip_tz, (e.spent_at AT TIME ZONE e.trip_tz)::date, minor, e.currency,
            jpy, e.merchant_name, e.trip_id, e.day_id, e.card_id, 'shared', e.notes, e.id, e.created_by);
    INSERT INTO ledger_entries (id, transaction_id, account_id, amount_minor, base_minor_jpy, fx_rate, fx_source)
    VALUES (journey_uuidv7(), tx, acc, -minor, -jpy, CASE WHEN e.currency <> 'JPY' THEN rate END, CASE WHEN e.currency <> 'JPY' THEN 'ecb' END);
    INSERT INTO ledger_splits (id, transaction_id, category_id, amount_minor, currency, base_minor_jpy)
    VALUES (journey_uuidv7(), tx, cat, minor, e.currency, jpy);
    IF e.receipt_media_id IS NOT NULL THEN
      INSERT INTO ledger_attachments (transaction_id, media_id) VALUES (tx, e.receipt_media_id) ON CONFLICT DO NOTHING;
    END IF;
    moved := moved + 1;
  END LOOP;
  RETURN moved;
END $$;
SELECT journey_backfill_expenses();

INSERT INTO budgets (id, kind, trip_id, amount_minor, currency)
SELECT journey_uuidv7(), 'trip', t.id, b.amount, b.currency
FROM trips t CROSS JOIN LATERAL (VALUES (t.budget_jpy, 'JPY'), (t.budget_krw, 'KRW')) AS b(amount, currency)
WHERE b.amount IS NOT NULL AND b.amount > 0
ON CONFLICT DO NOTHING;

-- 외부 장소 번호가 있는 기존 카드의 좌표는 Google에서 받은 값이므로 갱신 대상으로 표시한다.
UPDATE plan_cards SET coord_source = CASE WHEN external_provider = 'google' THEN 'google' ELSE 'user' END,
                      coord_fetched_at = updated_at
WHERE geom IS NOT NULL AND coord_source IS NULL;
