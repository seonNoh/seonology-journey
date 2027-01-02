package ledger

import (
	"strings"
	"testing"
	"time"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// 명세서를 읽고 쓰는 모든 문장은 올린 사람으로 거르고, 번호가 매개변수와 맞아야 한다.
func TestImportStatements(t *testing.T) {
	db := &recorder{}
	repo := Repository{db}
	ctx, id, me := t.Context(), sqlID(), "me"
	value := app.StoredImport{ID: id, AccountID: id, Encoding: "cp932", SHA256: []byte("x"), Raw: &secret.Sealed{Data: []byte("c"), KeyID: "k"},
		RawExpiresAt: time.Now(), State: app.ImportPreviewed}
	if err := repo.SaveImport(ctx, me, value); err != nil {
		t.Fatal(err)
	}
	if spec, ok := db.sent[1].args[4].(*string); !ok || spec != nil { // 첫 문장은 이전 미리 보기를 지운다
		t.Errorf("형식을 찾지 못한 명세서의 spec %v", db.sent[1].args[4])
	}
	if _, err := repo.LockImport(ctx, me, id); err != nil {
		t.Fatal(err)
	}
	if err := repo.CommitImport(ctx, me, value); err != nil {
		t.Fatal(err)
	}
	if lines, ok := db.sent[3].args[3].([]int); !ok || lines == nil {
		t.Error("제외한 줄이 NULL이다")
	}
	if err := repo.FinishImport(ctx, me, id, app.ImportDone); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ImportCaptures(ctx, me, id, true); err != nil {
		t.Fatal(err)
	}
	for _, sent := range db.sent {
		if !strings.Contains(sent.sql, "owner_sub") && !strings.Contains(sent.sql, "c.visible_to") {
			t.Errorf("올린 사람으로 거르지 않는다: %s", sent.sql)
		}
	}
	if _, err := repo.ImportProfiles(ctx); err != nil {
		t.Fatal(err)
	}
	// 바뀐 행이 없으면 처음부터 있던 형식의 이름이다.
	if _, err := repo.SaveImportProfile(ctx, app.ImportProfile{ID: id, Name: "PayPay", Spec: []byte("{}")}); err != domain.ErrAlreadyExists {
		t.Errorf("처음부터 있던 형식: %v", err)
	}
	for _, sent := range db.sent {
		highest := map[string]bool{}
		for _, match := range placeholder.FindAllStringSubmatch(sent.sql, -1) {
			highest[match[1]] = true
		}
		if len(highest) != len(sent.args) {
			t.Errorf("매개변수 %d개, 자리 %d개: %s", len(sent.args), len(highest), sent.sql)
		}
	}
}
