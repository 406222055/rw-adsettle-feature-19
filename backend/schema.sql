CREATE TABLE ad_campaigns (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  client_name VARCHAR(120) NOT NULL,
  campaign_name VARCHAR(160) NOT NULL,
  channel VARCHAR(40) NOT NULL,
  start_date DATE NOT NULL,
  end_date DATE NOT NULL,
  unit_price DECIMAL(12,2) NOT NULL CHECK (unit_price > 0),
  quoted_quantity INTEGER NOT NULL CHECK (quoted_quantity > 0),
  quote_amount DECIMAL(14,2) NOT NULL CHECK (quote_amount >= 0),
  executed_quantity INTEGER NOT NULL DEFAULT 0 CHECK (executed_quantity >= 0),
  execution_note VARCHAR(500) NOT NULL DEFAULT '',
  settlement_amount DECIMAL(14,2) NOT NULL DEFAULT 0 CHECK (settlement_amount >= 0),
  settlement_status VARCHAR(24) NOT NULL DEFAULT 'none' CHECK (settlement_status IN ('none','pending','confirmed')),
  status VARCHAR(32) NOT NULL DEFAULT 'quoted' CHECK (status IN ('quoted','executing','settlement_pending','settled')),
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  settled_at DATETIME NULL,
  CONSTRAINT ck_campaign_period CHECK (end_date >= start_date)
);

CREATE INDEX idx_ad_campaigns_status ON ad_campaigns(status);
CREATE INDEX idx_ad_campaigns_client_name ON ad_campaigns(client_name);
CREATE INDEX idx_ad_campaigns_updated_at ON ad_campaigns(updated_at);

CREATE TABLE ad_settlement_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  campaign_id INTEGER NOT NULL,
  event_type VARCHAR(32) NOT NULL CHECK (event_type IN ('quote_created','execution_recorded','settlement_generated','settlement_confirmed')),
  event_note VARCHAR(500) NOT NULL DEFAULT '',
  amount DECIMAL(14,2) NOT NULL DEFAULT 0 CHECK (amount >= 0),
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  FOREIGN KEY (campaign_id) REFERENCES ad_campaigns(id)
);

CREATE INDEX idx_ad_settlement_events_campaign_id ON ad_settlement_events(campaign_id);

INSERT INTO ad_campaigns (
  client_name, campaign_name, channel, start_date, end_date,
  unit_price, quoted_quantity, quote_amount, executed_quantity,
  execution_note, settlement_amount, settlement_status, status
) VALUES
('北辰生鲜', '六月搜索投放', '搜索广告', '2026-06-10', '2026-06-24', 4.80, 12000, 57600.00, 9800, '已完成截至昨日的搜索点击交付。', 47040.00, 'pending', 'executing'),
('都会健身', '会员 App 召回投放', '信息流广告', '2026-06-01', '2026-06-18', 2.20, 30000, 66000.00, 31500, '超量投放已由客户经理确认。', 69300.00, 'confirmed', 'settled');
