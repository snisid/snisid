-- SNISID DATA BASE — Migration 022 (Axe 6 : ANALYSE PRÉDICTIVE) — DOWN
-- Suppression inverse de 022_risk_score_proactive.up.sql.

DROP FUNCTION IF EXISTS snisid_risk.predict_zone_risk(TEXT, INT, TIMESTAMPTZ);
DROP TABLE IF EXISTS snisid_risk.risk_zone_score;
DROP TABLE IF EXISTS snisid_risk.risk_event;
DROP TABLE IF EXISTS snisid_risk.risk_factor_weight;
DROP TYPE IF EXISTS snisid_risk.risk_level;
DROP TYPE IF EXISTS snisid_risk.risk_factor_type;
DROP SCHEMA IF EXISTS snisid_risk;
