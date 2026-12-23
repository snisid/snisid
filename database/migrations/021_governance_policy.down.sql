-- Reversal of migration 021 (axe 5 GOVERNANCE_POLICY)
DROP FUNCTION IF EXISTS snisid_gov_policy.query_by_policy(TEXT, snisid_gov_policy.access_level, TEXT, DATE);
DROP TABLE IF EXISTS snisid_gov_policy.data_access_log;
DROP TABLE IF EXISTS snisid_gov_policy.gov_policy_rule;
DROP TABLE IF EXISTS snisid_gov_policy.gov_mou;
DROP TABLE IF EXISTS snisid_gov_policy.gov_data;
DROP TYPE IF EXISTS snisid_gov_policy.partner_status;
DROP TYPE IF EXISTS snisid_gov_policy.partner_type;
DROP TYPE IF EXISTS snisid_gov_policy.legal_basis;
DROP TYPE IF EXISTS snisid_gov_policy.access_level;
DROP SCHEMA IF EXISTS snisid_gov_policy;
