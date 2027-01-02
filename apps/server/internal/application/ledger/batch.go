package ledger

import (
	"context"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const maxBatch = 200

// BatchTransactions는 고른 거래를 한 트랜잭션에서 처리한다. 없거나 버전이 다른 거래는 건너뛰고 결과에 담는다.
// 나머지 가운데 하나라도 처리할 수 없으면 모두 취소한다.
func (s *Service) BatchTransactions(ctx context.Context, userSub string, in BatchRequest) (BatchResult, error) {
	patch, err := s.batchPatch(ctx, userSub, in)
	if err != nil {
		return BatchResult{}, err
	}
	if len(in.Items) == 0 || len(in.Items) > maxBatch {
		return BatchResult{}, invalid("거래 수")
	}
	ids := make([]domain.ID, 0, len(in.Items))
	seen := make(map[domain.ID]bool, len(in.Items))
	for _, item := range in.Items {
		if seen[item.ID] {
			return BatchResult{}, invalid("중복된 거래")
		}
		seen[item.ID] = true
		ids = append(ids, item.ID)
	}
	var result BatchResult
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		result = BatchResult{}
		locked, err := s.Transactions.LockTransactions(ctx, userSub, ids)
		if err != nil {
			return err
		}
		current := make(map[domain.ID]Transaction, len(locked))
		for _, tx := range locked {
			if (tx.DeletedAt != nil) == (in.Action == BatchRestore) {
				current[tx.ID] = tx
			}
		}
		var touched []domain.ID
		var purchases [][2]Transaction
		for _, item := range in.Items {
			tx, ok := current[item.ID]
			if !ok {
				result.Missing = append(result.Missing, item.ID)
				continue
			}
			if tx.Version != item.Version {
				result.Conflicts = append(result.Conflicts, VersionedID{ID: item.ID, Version: tx.Version})
				continue
			}
			accounts := accountIDs(tx.Entries)
			switch in.Action {
			case BatchDelete:
				err = s.Transactions.DeleteTransaction(ctx, userSub, tx.ID)
				purchases = append(purchases, [2]Transaction{tx, s.trashed(tx)})
			case BatchRestore:
				var restored Transaction
				restored, err = s.Transactions.RestoreTransaction(ctx, userSub, tx.ID, tx.Version)
				purchases = append(purchases, [2]Transaction{tx, restored})
			default:
				one := patch
				one.Version = tx.Version
				if in.Action == BatchConfirm && tx.Status == StatusPending {
					posted := StatusPosted
					one.Status = &posted
				}
				_, accounts, err = s.apply(ctx, userSub, tx, one)
			}
			if err != nil {
				return err
			}
			touched = append(touched, accounts...)
			result.Succeeded = append(result.Succeeded, tx.ID)
		}
		// 고른 거래에 수수료도 들어 있을 수 있다. 먼저 처리하면 그 거래의 버전이 바뀌므로 모두 처리한 뒤에 적용한다.
		for _, purchase := range purchases {
			fees, err := s.purchaseChanged(ctx, userSub, purchase[0], purchase[1])
			if err != nil {
				return err
			}
			touched = append(touched, fees...)
		}
		return s.Accounts.TouchAccounts(ctx, userSub, touched)
	})
	if err != nil {
		return BatchResult{}, err
	}
	return result, nil
}

// batchPatch는 모든 거래에 똑같이 적용할 수정이다. 삭제와 되살리기는 빈 수정이다.
func (s *Service) batchPatch(ctx context.Context, userSub string, in BatchRequest) (TransactionPatch, error) {
	var patch TransactionPatch
	confirmed := ReviewConfirmed
	switch in.Action {
	case BatchDelete, BatchRestore:
	case BatchConfirm:
		patch.ReviewState = &confirmed
	case BatchSetCategory:
		if in.CategoryID == nil {
			return patch, invalid("분류")
		}
		if err := s.categoryExists(ctx, userSub, *in.CategoryID); err != nil {
			return patch, err
		}
		patch.CategoryID, patch.ReviewState = in.CategoryID, &confirmed
	case BatchSetTrip:
		if !in.TripID.Set {
			return patch, invalid("여행")
		}
		patch.TripID = in.TripID
	case BatchSetScope:
		if in.Scope == nil || !validScope(in.Scope) {
			return patch, invalid("분담 구분")
		}
		patch.Scope = in.Scope
	default:
		return patch, invalid("처리 방법")
	}
	return patch, nil
}
