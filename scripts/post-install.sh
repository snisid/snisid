#!/usr/bin/env bash
# SNISID — Post-Installation Configuration
set -euo pipefail

SNISID_DIR="/opt/snisid"
LOG_FILE="/var/log/snisid-postinstall.log"

log() { echo "$(date '+%Y-%m-%d %H:%M:%S') $*" | tee -a "$LOG_FILE"; }

log "[1/9] Génération du certificat SSL auto-signé..."
mkdir -p /etc/snisid/ssl
openssl req -x509 -nodes -days 3650 -newkey rsa:4096 \
    -keyout /etc/snisid/ssl/snisid.key \
    -out /etc/snisid/ssl/snisid.crt \
    -subj "/C=HT/O=SNISID/CN=snisid.gov.ht"

log "[2/9] Configuration Keycloak..."
kubectl exec deployment/keycloak -n snisid -- /opt/keycloak/bin/kcadm.sh \
    create realms -s realm=SNISID -s enabled=true

log "[3/9] Création des index Neo4j..."
kubectl exec deployment/neo4j -n snisid -- cypher-shell \
    "CREATE INDEX citizen_nin IF NOT EXISTS FOR (c:Citoyen) ON (c.nin)"

log "[4/9] Exécution des migrations Alembic..."
kubectl exec deployment/snisid-backend -n snisid -- alembic upgrade head

log "[5/9] Configuration alertes Prometheus..."
kubectl apply -f ${SNISID_DIR}/monitoring/alert-rules.yaml 2>/dev/null || true

log "[6/9] Import dashboards Grafana..."
kubectl apply -f ${SNISID_DIR}/monitoring/dashboards/ 2>/dev/null || true

log "[7/9] Vérification des endpoints de santé..."
endpoints=("https://localhost/health" "https://localhost:3000/api/health")
for ep in "${endpoints[@]}"; do
    if curl -skf "$ep" >/dev/null 2>&1; then
        log "  ✅ $ep"
    else
        log "  ⚠️  $ep ne répond pas"
    fi
done

log "[8/9] Application des politiques OPA..."
kubectl apply -f ${SNISID_DIR}/governance/opa-policies/ 2>/dev/null || true

log "[9/9] Génération du rapport d'installation..."
cat <<RAPPORT > /var/log/snisid-install-report.md
# Rapport d'Installation SNISID
- Date: $(date)
- Version: 1.0.0
- Statut: INSTALLÉ
- Services: K3s, PostgreSQL, Neo4j, Redis, Kafka, Keycloak, Prometheus, Grafana
- Backend: https://localhost/health
- Frontend: https://localhost
RAPPORT

log "Post-installation terminée."
