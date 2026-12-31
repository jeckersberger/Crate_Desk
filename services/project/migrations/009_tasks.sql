-- Tasks with a responsible person and a deadline. The checklist of a project
-- (008) stays as it is. Names are snapshots: they come from other services and
-- must stay readable when a person, customer or device is removed there.
CREATE TABLE tasks (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    title TEXT NOT NULL CHECK (title <> '' AND char_length(title) <= 200),
    description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('open', 'in_progress', 'done')),
    priority TEXT NOT NULL CHECK (priority IN ('low', 'normal', 'high')),
    assignee_id UUID,
    assignee_name TEXT NOT NULL DEFAULT '',
    -- Without a time due_at is the start of the day; overdue_at is always the
    -- moment from which the task counts as overdue.
    due_at TIMESTAMPTZ,
    due_has_time BOOLEAN NOT NULL DEFAULT FALSE,
    overdue_at TIMESTAMPTZ,
    project_id UUID REFERENCES projects(id) ON DELETE CASCADE,
    customer_id UUID,
    customer_name TEXT NOT NULL DEFAULT '',
    equipment_id UUID,
    equipment_name TEXT NOT NULL DEFAULT '',
    created_by UUID NOT NULL,
    created_by_name TEXT NOT NULL DEFAULT '',
    completed_by UUID,
    completed_by_name TEXT NOT NULL DEFAULT '',
    completed_at TIMESTAMPTZ,
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((due_at IS NULL) = (overdue_at IS NULL)),
    CHECK ((status = 'done') = (completed_at IS NOT NULL)),
    CHECK ((completed_at IS NULL) = (completed_by IS NULL))
);
CREATE INDEX tasks_tenant_status ON tasks(tenant_id, status, overdue_at);
CREATE INDEX tasks_assignee ON tasks(tenant_id, assignee_id) WHERE assignee_id IS NOT NULL;
CREATE INDEX tasks_project ON tasks(project_id) WHERE project_id IS NOT NULL;
CREATE INDEX tasks_reminder ON tasks(due_at) WHERE status <> 'done' AND assignee_id IS NOT NULL AND due_at IS NOT NULL;

-- Notifications still to be handed to the notification service. The id is used
-- there as well, so a repeated delivery never creates a second message. One
-- message per person and occasion: the revision for an assignment, the reminder
-- time for a deadline.
CREATE TABLE task_notifications (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    user_id UUID NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('assigned', 'due')),
    occurrence BIGINT NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    sent_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (task_id, user_id, kind, occurrence)
);
CREATE INDEX task_notifications_pending ON task_notifications(next_attempt_at) WHERE sent_at IS NULL;
