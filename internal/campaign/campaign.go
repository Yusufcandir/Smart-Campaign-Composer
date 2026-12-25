// Package campaign üretilen kampanyayı değişmez bir versiyon olarak kaydeder ve önizlemesini hesaplar.
package campaign

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

// Draft doğrulanmış bir üretim sonucudur.
type Draft struct {
	Brief           string
	Rule            *segment.Rule
	SegmentWarnings []string

	// Recipients kuralın AsOf anındaki sonucudur ve pazarlamacıya gösterilen listenin kendisidir.
	// Sayı ve özet bundan hesaplanır, kayıtta kitle yeniden sorgulanmaz.
	AsOf       time.Time
	Recipients []segment.Recipient

	SMS, EmailSubject, EmailBody string
}

// version campaign_versions tablosunun bir satırıdır.
type version struct {
	id, campaignID  int64
	no              int
	brief           string
	rule            *segment.Rule
	segmentWarnings []string
	smsEnabled      bool
	sms             string
	emailEnabled    bool
	emailSubject    string
	emailBody       string
	asOf            time.Time
	hash            []byte
	recipients      int
}

// querier hem *pgxpool.Pool hem pgx.Tx olabilir.
type querier interface {
	segment.Querier
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Now "son N gün" penceresinin sayılacağı andır. PostgreSQL mikrosaniye saklar; daha hassas bir an
// kayıttan sonra değişir ve pencerenin sınırındaki kişi önizlemede kitleden çıkabilirdi.
func Now() time.Time { return time.Now().Truncate(time.Microsecond) }

// Create kampanyayı ve ilk versiyonunu tek transaction'da yazar.
func Create(ctx context.Context, pool *pgxpool.Pool, d Draft) (campaignID, versionID int64, err error) {
	v := &version{no: 1, brief: d.Brief, rule: d.Rule, segmentWarnings: d.SegmentWarnings, asOf: d.AsOf,
		smsEnabled: true, sms: d.SMS, emailEnabled: true, emailSubject: d.EmailSubject, emailBody: d.EmailBody}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO campaigns (brief) VALUES ($1) RETURNING id`, d.Brief).Scan(&v.campaignID)
		if err != nil {
			return err
		}
		return v.insert(ctx, tx, d.Recipients)
	})
	return v.campaignID, v.id, err
}

// insert versiyonu yazar. Sayı ve özet recipients'tan hesaplanır.
func (v *version) insert(ctx context.Context, db querier, recipients []segment.Recipient) error {
	v.hash, v.recipients = digest(v.outgoing(recipients)), len(v.reachable(recipients))
	return db.QueryRow(ctx, `
		INSERT INTO campaign_versions (campaign_id, version_no, brief, segment, segment_warnings,
			sms_enabled, sms_body, email_enabled, email_subject, email_body, as_of, audience_hash, recipient_count)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING id`,
		v.campaignID, v.no, v.brief, v.rule, v.segmentWarnings, v.smsEnabled, v.sms,
		v.emailEnabled, v.emailSubject, v.emailBody, v.asOf, v.hash, v.recipients).Scan(&v.id)
}

// latest kampanyanın son versiyonunu okur. Kampanya yoksa hata pgx.ErrNoRows'tur.
func latest(ctx context.Context, db querier, campaignID int64) (*version, error) {
	v := version{campaignID: campaignID}
	err := db.QueryRow(ctx, `
		SELECT id, version_no, brief, segment, segment_warnings, sms_enabled, sms_body,
			email_enabled, email_subject, email_body, as_of, audience_hash, recipient_count
		FROM campaign_versions WHERE campaign_id = $1 ORDER BY version_no DESC LIMIT 1`, campaignID).
		Scan(&v.id, &v.no, &v.brief, &v.rule, &v.segmentWarnings, &v.smsEnabled, &v.sms,
			&v.emailEnabled, &v.emailSubject, &v.emailBody, &v.asOf, &v.hash, &v.recipients)
	return &v, err
}

// ErrorKind veritabanı hatasının loga yazılabilen türüdür. Hata metni yazılmaz, sorgunun
// değerlerinden (brief, mesaj, isim) parça içerebilir.
func ErrorKind(err error) string {
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr):
		return "postgres " + pgErr.Code
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, pgx.ErrNoRows):
		return "no_rows"
	}
	return "other"
}
