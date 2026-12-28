package campaign

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func deleteCampaign(pool *pgxpool.Pool, id any) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /api/campaigns/{id}", Delete(pool))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("DELETE", fmt.Sprintf("/api/campaigns/%v", id), nil))
	return rec
}

func wantDeleted(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != 204 || rec.Body.Len() != 0 {
		t.Errorf("durum = %d, gövde = %s", rec.Code, rec.Body)
	}
}

// wantRows üç tabloda kalan satırları doğrular; yarım kalmış silme veya onay burada görünür.
func wantRows(t *testing.T, pool *pgxpool.Pool, campaigns, versions, messages int) {
	t.Helper()
	var c, v, m int
	if err := pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM campaigns),
		(SELECT count(*) FROM campaign_versions), (SELECT count(*) FROM messages)`).Scan(&c, &v, &m); err != nil {
		t.Fatal(err)
	}
	if c != campaigns || v != versions || m != messages {
		t.Errorf("%d kampanya, %d versiyon, %d mesaj; beklenen %d, %d, %d", c, v, m, campaigns, versions, messages)
	}
}

func TestDeleteRemovesAllVersions(t *testing.T) {
	pool, d := setup(t)
	id, version := create(t, pool, d)
	other, _ := create(t, pool, d)
	decode[campaignResponse](t, post(pool, id, request(version, newSMS, newEmail)), 201)
	wantRows(t, pool, 2, 3, 0)

	wantDeleted(t, deleteCampaign(pool, id))
	wantRows(t, pool, 1, 1, 0)
	getCampaign(t, pool, other)
	wantError(t, get(pool, id), 404, "not_found")
	for _, missing := range []any{id, 0, "abc", "99999999999999999999"} {
		wantError(t, deleteCampaign(pool, missing), 404, "not_found")
	}
}

func TestApprovedCampaignCannotBeDeleted(t *testing.T) {
	pool, id, version := setupIstanbul(t)
	decode[approvalResponse](t, approveVersion(pool, id, version), 200)
	wantError(t, deleteCampaign(pool, id), 409, "already_approved")
	wantRows(t, pool, 1, 1, 5)
}

// Kampanya satırı silinemezse versiyonları da kalır.
func TestFailedDeleteLeavesCampaign(t *testing.T) {
	pool, id, version := setupIstanbul(t)
	exec(t, pool, `CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE 'dur'; END $$;
		CREATE TRIGGER refuse BEFORE DELETE ON campaigns FOR EACH ROW EXECUTE FUNCTION refuse();`)
	wantError(t, deleteCampaign(pool, id), 500, "internal")
	wantRows(t, pool, 1, 1, 0)
	decode[approvalResponse](t, approveVersion(pool, id, version), 200)
}

// race iki isteği kampanyanın kilidinde sırayla bekletir, sonra ikisini birden bırakır.
func race(t *testing.T, pool *pgxpool.Pool, id int64, first, second func() *httptest.ResponseRecorder) (a, b *httptest.ResponseRecorder) {
	t.Helper()
	one, two := make(chan *httptest.ResponseRecorder, 1), make(chan *httptest.ResponseRecorder, 1)
	tx := hold(t, pool, id)
	go func() { one <- first() }()
	waitForLocks(t, pool, 1)
	go func() { two <- second() }()
	waitForLocks(t, pool, 2)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return <-one, <-two
}

func TestDeleteAndApproveRace(t *testing.T) {
	t.Run("önce silme", func(t *testing.T) {
		pool, id, version := setupIstanbul(t)
		deleted, approved := race(t, pool, id,
			func() *httptest.ResponseRecorder { return deleteCampaign(pool, id) },
			func() *httptest.ResponseRecorder { return approveVersion(pool, id, version) })
		wantDeleted(t, deleted)
		wantError(t, approved, 404, "not_found")
		wantRows(t, pool, 0, 0, 0)
	})
	t.Run("önce onay", func(t *testing.T) {
		pool, id, version := setupIstanbul(t)
		approved, deleted := race(t, pool, id,
			func() *httptest.ResponseRecorder { return approveVersion(pool, id, version) },
			func() *httptest.ResponseRecorder { return deleteCampaign(pool, id) })
		decode[approvalResponse](t, approved, 200)
		wantError(t, deleted, 409, "already_approved")
		wantRows(t, pool, 1, 1, 5)
	})
}

func TestDeleteAndEditRace(t *testing.T) {
	t.Run("önce silme", func(t *testing.T) {
		pool, id, version := setupIstanbul(t)
		deleted, edited := race(t, pool, id,
			func() *httptest.ResponseRecorder { return deleteCampaign(pool, id) },
			func() *httptest.ResponseRecorder { return post(pool, id, request(version, newSMS, newEmail)) })
		wantDeleted(t, deleted)
		wantError(t, edited, 404, "not_found")
		wantRows(t, pool, 0, 0, 0)
	})
	// Silme beklerken yazılan versiyon da silinir.
	t.Run("önce düzenleme", func(t *testing.T) {
		pool, id, version := setupIstanbul(t)
		edited, deleted := race(t, pool, id,
			func() *httptest.ResponseRecorder { return post(pool, id, request(version, newSMS, newEmail)) },
			func() *httptest.ResponseRecorder { return deleteCampaign(pool, id) })
		decode[campaignResponse](t, edited, 201)
		wantDeleted(t, deleted)
		wantRows(t, pool, 0, 0, 0)
	})
}

func TestConcurrentDeletesSucceedOnce(t *testing.T) {
	pool, id, _ := setupIstanbul(t)
	remove := func() *httptest.ResponseRecorder { return deleteCampaign(pool, id) }
	first, second := race(t, pool, id, remove, remove)
	wantDeleted(t, first)
	wantError(t, second, 404, "not_found")
}

// Okuma onay ile versiyon sorgularının arasındayken silinen kampanya sunucu hatası sayılmaz.
func TestReadDuringDelete(t *testing.T) {
	pool, id, _ := setupIstanbul(t)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tx.Rollback(t.Context()) })
	if _, err := tx.Exec(t.Context(), `LOCK TABLE campaign_versions`); err != nil {
		t.Fatal(err)
	}
	read := make(chan *httptest.ResponseRecorder, 1)
	go func() { read <- get(pool, id) }()
	waitForLocks(t, pool, 1)
	if _, err := tx.Exec(t.Context(), `DELETE FROM campaign_versions`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `DELETE FROM campaigns`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantError(t, <-read, 404, "not_found")
}
