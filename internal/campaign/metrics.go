package campaign

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/metrics"
)

var (
	channelLabel = metrics.Label{Name: "channel", Values: []string{"sms", "email"}}
	// messages_status kuralındaki durumlarla aynıdır, bir test karşılaştırır.
	statusLabel = metrics.Label{Name: "status", Values: []string{"pending", "sending", "sent", "failed", "uncertain", "skipped"}}
)

// Metrics bütün kampanyaların mesajlarını ve kanalların duraklamasını her istekte veritabanından okur.
func Metrics(ctx context.Context, db querier) ([]*metrics.Metric, error) {
	messages := metrics.New("gauge", "campaign_messages", "Messages of all campaigns by channel and status.", channelLabel, statusLabel)
	paused := metrics.New("gauge", "campaign_channel_paused_seconds", "Seconds until the channel resumes sending, 0 if it is not paused.", channelLabel)

	var channel, status string
	var n int64
	rows, _ := db.Query(ctx, `SELECT channel, status, count(*) FROM messages GROUP BY channel, status`)
	if _, err := pgx.ForEachRow(rows, []any{&channel, &status, &n}, func() error {
		messages.Add(n, channel, status)
		return nil
	}); err != nil {
		return nil, err
	}
	rows, _ = db.Query(ctx, `SELECT channel, ceil(extract(epoch FROM paused_until - now()))::bigint FROM channels WHERE paused_until > now()`)
	if _, err := pgx.ForEachRow(rows, []any{&channel, &n}, func() error {
		paused.Add(n, channel)
		return nil
	}); err != nil {
		return nil, err
	}
	return []*metrics.Metric{messages, paused}, nil
}
