CREATE TABLE users (
    id            bigint PRIMARY KEY,
    first_name    text NOT NULL,  -- boş olabilir, o zaman yedek hitap kullanılır
    email         text CONSTRAINT users_email_unique UNIQUE
                  CONSTRAINT users_email_lowercase CHECK (email = lower(email) AND email <> ''),
    phone         text CONSTRAINT users_phone_unique UNIQUE
                  CONSTRAINT users_phone_format CHECK (phone ~ '^\+[1-9][0-9]{7,14}$'),
    city          text NOT NULL,
    sms_consent   boolean NOT NULL,
    email_consent boolean NOT NULL
);

CREATE TABLE events (
    id           bigint PRIMARY KEY,
    user_id      bigint NOT NULL REFERENCES users (id),
    type         text NOT NULL CONSTRAINT events_type CHECK (type IN ('cart_add', 'purchase')),
    occurred_at  timestamptz NOT NULL,
    amount_kurus bigint CONSTRAINT events_amount_positive CHECK (amount_kurus > 0),
    CONSTRAINT events_amount_only_on_purchase CHECK ((type = 'purchase') = (amount_kurus IS NOT NULL))
);
CREATE INDEX events_user_type_time ON events (user_id, type, occurred_at);

CREATE TABLE campaigns (
    id                  bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brief               text NOT NULL CONSTRAINT campaigns_brief_length CHECK (char_length(brief) BETWEEN 1 AND 2000),
    created_at          timestamptz NOT NULL DEFAULT now(),
    approved_version_id bigint,
    approved_at         timestamptz,
    CONSTRAINT campaigns_approval_complete CHECK ((approved_version_id IS NULL) = (approved_at IS NULL))
);

-- Satırlar değişmez; her değişiklik yeni versiyon satırıdır.
CREATE TABLE campaign_versions (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    campaign_id     bigint NOT NULL REFERENCES campaigns (id),
    version_no      integer NOT NULL,
    brief           text NOT NULL,
    segment         jsonb NOT NULL,
    sms_enabled     boolean NOT NULL,
    sms_body        text NOT NULL,
    email_enabled   boolean NOT NULL,
    email_subject   text NOT NULL,
    email_body      text NOT NULL,
    as_of           timestamptz NOT NULL,  -- "son N gün" bu andan geriye sayılır
    audience_hash   bytea NOT NULL CONSTRAINT campaign_versions_hash_length CHECK (octet_length(audience_hash) = 32),
    recipient_count integer NOT NULL CONSTRAINT campaign_versions_recipient_count CHECK (recipient_count >= 0),
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT campaign_versions_number_unique UNIQUE (campaign_id, version_no),
    CONSTRAINT campaign_versions_campaign_and_id UNIQUE (campaign_id, id),
    CONSTRAINT campaign_versions_has_channel CHECK (sms_enabled OR email_enabled)
);

ALTER TABLE campaigns ADD CONSTRAINT campaigns_approved_version_is_own
    FOREIGN KEY (id, approved_version_id) REFERENCES campaign_versions (campaign_id, id);

CREATE TABLE channels (
    channel      text PRIMARY KEY,
    paused_until timestamptz  -- 429 sonrası bütün worker'lar buna uyar
);
INSERT INTO channels (channel) VALUES ('sms'), ('email');

CREATE TABLE messages (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),  -- Idempotency-Key olarak da gider
    campaign_id         bigint NOT NULL,
    version_id          bigint NOT NULL,
    user_id             bigint NOT NULL REFERENCES users (id),
    channel             text NOT NULL REFERENCES channels (channel),
    destination         text NOT NULL,
    subject             text,
    body                text NOT NULL,
    status              text NOT NULL DEFAULT 'pending' CONSTRAINT messages_status
                        CHECK (status IN ('pending', 'sending', 'sent', 'failed', 'skipped', 'uncertain')),
    attempts            integer NOT NULL DEFAULT 0,
    claim_no            integer NOT NULL DEFAULT 0,
    maybe_accepted      boolean NOT NULL DEFAULT false,
    next_attempt_at     timestamptz NOT NULL DEFAULT now(),
    lease_until         timestamptz,
    deadline_at         timestamptz NOT NULL,
    last_error          text,
    provider_message_id text,
    created_at          timestamptz NOT NULL DEFAULT now(),
    finished_at         timestamptz,
    CONSTRAINT messages_once_per_user_and_channel UNIQUE (campaign_id, user_id, channel),
    CONSTRAINT messages_version_is_own
        FOREIGN KEY (campaign_id, version_id) REFERENCES campaign_versions (campaign_id, id),
    CONSTRAINT messages_subject_only_on_email CHECK ((channel = 'email') = (subject IS NOT NULL)),
    CONSTRAINT messages_lease_only_while_sending CHECK ((status = 'sending') = (lease_until IS NOT NULL)),
    CONSTRAINT messages_finished_at_only_when_final
        CHECK ((status IN ('pending', 'sending')) = (finished_at IS NULL)),
    CONSTRAINT messages_maybe_accepted_is_not_failed
        CHECK (NOT (maybe_accepted AND status IN ('failed', 'skipped'))),
    CONSTRAINT messages_uncertain_needs_maybe_accepted CHECK (status <> 'uncertain' OR maybe_accepted)
);
CREATE INDEX messages_next ON messages (channel, next_attempt_at) WHERE status = 'pending';
CREATE INDEX messages_expired_lease ON messages (lease_until) WHERE status = 'sending';
CREATE INDEX messages_deadline ON messages (deadline_at) WHERE status = 'pending';

CREATE TABLE rate_slots (
    channel    text NOT NULL REFERENCES channels (channel),
    slot_no    integer NOT NULL CONSTRAINT rate_slots_number CHECK (slot_no BETWEEN 1 AND 100),
    free_at    timestamptz NOT NULL DEFAULT now(),
    message_id uuid,     -- slotu yalnızca
    claim_no   integer,  -- bu deneme boşaltabilir
    PRIMARY KEY (channel, slot_no),
    CONSTRAINT rate_slots_owner_complete CHECK ((message_id IS NULL) = (claim_no IS NULL))
);
INSERT INTO rate_slots (channel, slot_no)
SELECT channel, slot_no FROM channels CROSS JOIN generate_series(1, 100) AS slot_no;
