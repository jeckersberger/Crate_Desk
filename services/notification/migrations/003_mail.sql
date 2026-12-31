-- Mail module: mailboxes (IMAP + SMTP), received and sent messages, drafts.

CREATE TABLE mail_mailboxes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    -- Only personal mailboxes have an owner; everybody else must not see them.
    owner_user_id UUID,
    created_by UUID NOT NULL,
    type VARCHAR(20) NOT NULL CHECK (type IN ('general', 'invoices', 'personal')),
    label VARCHAR(200) NOT NULL,
    email VARCHAR(254) NOT NULL,
    sender_name VARCHAR(200) NOT NULL DEFAULT '',
    imap_host VARCHAR(253) NOT NULL,
    imap_port INT NOT NULL CHECK (imap_port BETWEEN 1 AND 65535),
    imap_tls_mode VARCHAR(10) NOT NULL CHECK (imap_tls_mode IN ('implicit', 'starttls')),
    smtp_host VARCHAR(253) NOT NULL,
    smtp_port INT NOT NULL CHECK (smtp_port BETWEEN 1 AND 65535),
    smtp_tls_mode VARCHAR(10) NOT NULL CHECK (smtp_tls_mode IN ('implicit', 'starttls')),
    username VARCHAR(320) NOT NULL,
    -- AES-256-GCM, bound to tenant and mailbox. NULL after the mailbox was removed.
    sealed_password BYTEA,
    -- A new generation starts whenever UIDs of the server lose their meaning.
    sync_generation INT NOT NULL DEFAULT 1,
    uid_validity BIGINT NOT NULL DEFAULT 0,
    last_uid BIGINT NOT NULL DEFAULT 0,
    sync_lease_until TIMESTAMPTZ,
    next_sync_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_sync_at TIMESTAMPTZ,
    sync_error VARCHAR(50) NOT NULL DEFAULT '',
    sync_failures INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ,
    CHECK ((type = 'personal') = (owner_user_id IS NOT NULL)),
    CHECK (deleted_at IS NOT NULL OR sealed_password IS NOT NULL)
);

CREATE UNIQUE INDEX idx_mail_mailboxes_shared_email ON mail_mailboxes (tenant_id, lower(email)) WHERE type <> 'personal';
CREATE UNIQUE INDEX idx_mail_mailboxes_personal_email ON mail_mailboxes (tenant_id, owner_user_id, lower(email)) WHERE type = 'personal';
CREATE INDEX idx_mail_mailboxes_due ON mail_mailboxes (next_sync_at) WHERE deleted_at IS NULL;

CREATE TABLE mail_messages (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    -- Drafts may exist without a mailbox.
    mailbox_id UUID REFERENCES mail_mailboxes(id) ON DELETE CASCADE,
    -- Author of drafts and sent messages; NULL for received messages.
    author_user_id UUID,
    direction VARCHAR(10) NOT NULL CHECK (direction IN ('inbound', 'outbound')),
    status VARCHAR(20) NOT NULL CHECK (status IN ('received', 'draft', 'sending', 'accepted', 'failed', 'unknown')),
    status_code VARCHAR(50) NOT NULL DEFAULT '',
    revision BIGINT NOT NULL DEFAULT 1,
    from_address TEXT NOT NULL DEFAULT '',
    from_name TEXT NOT NULL DEFAULT '',
    to_addresses TEXT[] NOT NULL DEFAULT '{}',
    cc_addresses TEXT[] NOT NULL DEFAULT '{}',
    reply_to TEXT NOT NULL DEFAULT '',
    subject TEXT NOT NULL DEFAULT '',
    preview TEXT NOT NULL DEFAULT '',
    body_text TEXT NOT NULL DEFAULT '',
    body_html TEXT NOT NULL DEFAULT '',
    -- The server copy was larger than the import limit; only headers are stored.
    is_truncated BOOLEAN NOT NULL DEFAULT FALSE,
    message_id TEXT NOT NULL DEFAULT '',
    in_reply_to TEXT NOT NULL DEFAULT '',
    reference_ids TEXT[] NOT NULL DEFAULT '{}',
    sync_generation INT,
    uid BIGINT,
    content_hash BYTEA,
    is_read BOOLEAN NOT NULL DEFAULT FALSE,
    archived_at TIMESTAMPTZ,
    project_id UUID,
    project_name TEXT NOT NULL DEFAULT '',
    received_at TIMESTAMPTZ,
    sent_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((direction = 'inbound') = (status = 'received')),
    CHECK (direction = 'outbound' OR (mailbox_id IS NOT NULL AND sync_generation IS NOT NULL AND uid IS NOT NULL AND received_at IS NOT NULL)),
    CHECK (direction = 'inbound' OR author_user_id IS NOT NULL),
    CHECK (status = 'draft' OR mailbox_id IS NOT NULL)
);

CREATE UNIQUE INDEX idx_mail_messages_uid ON mail_messages (mailbox_id, sync_generation, uid) WHERE direction = 'inbound';
CREATE INDEX idx_mail_messages_inbox ON mail_messages (tenant_id, mailbox_id, received_at DESC) WHERE direction = 'inbound';
CREATE INDEX idx_mail_messages_outbound ON mail_messages (tenant_id, status, created_at DESC) WHERE direction = 'outbound';
CREATE INDEX idx_mail_messages_message_id ON mail_messages (mailbox_id, message_id) WHERE direction = 'inbound';
CREATE INDEX idx_mail_messages_project ON mail_messages (tenant_id, project_id) WHERE project_id IS NOT NULL;

CREATE TABLE mail_attachments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    message_id UUID NOT NULL REFERENCES mail_messages(id) ON DELETE CASCADE,
    position INT NOT NULL,
    filename TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    size_bytes BIGINT NOT NULL,
    data BYTEA NOT NULL
);

CREATE INDEX idx_mail_attachments_message ON mail_attachments (message_id, position);

-- Address for notifications by e-mail, taken from the signed-in user when the
-- channel is switched on (this service has no user directory).
ALTER TABLE notification_preferences ADD COLUMN IF NOT EXISTS recipient_email VARCHAR(254) NOT NULL DEFAULT '';
