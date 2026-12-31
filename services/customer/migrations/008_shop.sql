-- Webshop: Einstellungen je Firma und Bestellungen. Ohne Eintrag ist der Shop aus.
CREATE TABLE shop_settings (
    tenant_id UUID PRIMARY KEY,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    mode TEXT NOT NULL DEFAULT 'request' CHECK (mode IN ('request', 'order')),
    show_prices BOOLEAN NOT NULL DEFAULT TRUE,
    pickup BOOLEAN NOT NULL DEFAULT TRUE,
    delivery BOOLEAN NOT NULL DEFAULT FALSE,
    greeting TEXT NOT NULL DEFAULT '',
    terms TEXT NOT NULL DEFAULT '',
    lead_hours INTEGER NOT NULL DEFAULT 24 CHECK (lead_hours BETWEEN 0 AND 8760),
    max_days INTEGER NOT NULL DEFAULT 90 CHECK (max_days BETWEEN 1 AND 366),
    retention_days INTEGER NOT NULL DEFAULT 180 CHECK (retention_days BETWEEN 1 AND 3650),
    last_number INTEGER NOT NULL DEFAULT 1000,
    updated_by UUID,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (pickup OR delivery),
    CHECK (mode = 'request' OR show_prices)
);

CREATE TABLE shop_orders (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    number TEXT NOT NULL,
    -- Kennung des Absendevorgangs: Zweimal abgeschickt bleibt es eine Bestellung.
    operation_id UUID NOT NULL,
    -- Zugang zur Statusseite; nach dem Entfernen der Personendaten leer.
    token TEXT UNIQUE,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'quoted', 'confirming', 'confirmed', 'rejected', 'cancelled')),
    mode TEXT NOT NULL CHECK (mode IN ('request', 'order')),
    -- Sprache, in der der Kunde den Shop benutzt hat; sie gilt für E-Mails und Angebot.
    language TEXT NOT NULL DEFAULT 'de',
    name TEXT NOT NULL,
    company TEXT NOT NULL DEFAULT '',
    email TEXT NOT NULL DEFAULT '',
    phone TEXT NOT NULL DEFAULT '',
    street TEXT NOT NULL DEFAULT '',
    zip TEXT NOT NULL DEFAULT '',
    city TEXT NOT NULL DEFAULT '',
    country TEXT NOT NULL DEFAULT '',
    fulfilment TEXT NOT NULL CHECK (fulfilment IN ('pickup', 'delivery')),
    delivery_street TEXT NOT NULL DEFAULT '',
    delivery_zip TEXT NOT NULL DEFAULT '',
    delivery_city TEXT NOT NULL DEFAULT '',
    remark TEXT NOT NULL DEFAULT '',
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL,
    days INTEGER NOT NULL,
    prices_shown BOOLEAN NOT NULL,
    kleinunternehmer BOOLEAN NOT NULL,
    vat_rate BIGINT NOT NULL,
    total_net BIGINT NOT NULL,
    total_vat BIGINT NOT NULL,
    total_gross BIGINT NOT NULL,
    -- Der Wortlaut, dem zugestimmt wurde. Leer: Es waren keine Bedingungen hinterlegt.
    terms_text TEXT NOT NULL DEFAULT '',
    terms_accepted_at TIMESTAMPTZ,
    message TEXT NOT NULL DEFAULT '',
    internal_note TEXT NOT NULL DEFAULT '',
    customer_id UUID,
    quote_id UUID,
    quote_number TEXT NOT NULL DEFAULT '',
    project_id UUID,
    handled_by UUID,
    -- Noch nicht gemeldeter Hinweis an die Firma: 'new', 'withdrawn' oder leer.
    notice TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    closed_at TIMESTAMPTZ,
    anonymized_at TIMESTAMPTZ,
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, operation_id),
    CHECK (ends_at > starts_at)
);
CREATE INDEX shop_orders_list ON shop_orders (tenant_id, status, created_at DESC);
CREATE INDEX shop_orders_email ON shop_orders (tenant_id, lower(email));
CREATE INDEX shop_orders_customer ON shop_orders (tenant_id, customer_id) WHERE customer_id IS NOT NULL;
CREATE INDEX shop_orders_notice ON shop_orders (id) WHERE notice <> '';
CREATE INDEX shop_orders_retention ON shop_orders (closed_at) WHERE anonymized_at IS NULL AND status IN ('rejected', 'cancelled');

CREATE TABLE shop_order_items (
    order_id UUID NOT NULL REFERENCES shop_orders (id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('device', 'type', 'set')),
    item_id UUID NOT NULL,
    name TEXT NOT NULL,
    unit TEXT NOT NULL,
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    -- Netto je Stück für den ganzen Zeitraum; leer: Preis auf Anfrage.
    unit_price_net BIGINT,
    included JSONB NOT NULL DEFAULT '[]',
    PRIMARY KEY (order_id, position)
);

-- Höchstens eine E-Mail je Bestellung und Anlass.
CREATE TABLE shop_mails (
    order_id UUID NOT NULL REFERENCES shop_orders (id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('received', 'confirmed', 'rejected')),
    state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'sending', 'sent', 'failed')),
    next_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (order_id, kind)
);
CREATE INDEX shop_mails_pending ON shop_mails (next_at) WHERE state = 'pending';
