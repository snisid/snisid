#!/usr/bin/env bash
# SNISID — Update Script with auto-rollback
set -euo pipefail

SNISID_VERSION="${1:-latest}"
BACKUP_DIR="/opt/snisid/backups/$(date +%Y%m%d_%H%M%S)"
LOG_FILE="/var/log/snisid-update.log"

log() { echo "$(date) $*" | tee -a "$LOG_FILE"; }

log "Mise à jour SNISID vers ${SNISID_VERSION}..."

# 1. Backup
log "[1/9] Sauvegarde..."
mkdir -p "$BACKUP_DIR"
kubectl get all -n snisid -o yaml > "$BACKUP_DIR/manifests.yaml" 2>/dev/null
helm list -n snisid -o json > "$BACKUP_DIR/helm-releases.json" 2>/dev/null

# 2. Download update
log "[2/9] Téléchargement..."
curl -sfL "https://releases.snisid.gov.ht/${SNISID_VERSION}.tar.gz" -o /tmp/snisid-update.tar.gz

# 3. Verify GPG
log "[3/9] Vérification signature..."
gpg --verify /tmp/snisid-update.tar.gz.sig /tmp/snisid-update.tar.gz 2>/dev/null || {
    log "ERREUR: Signature invalide"
    exit 1
}

# 4. Migrations DB
log "[4/9] Migrations base de données..."
kubectl exec deployment/snisid-backend -n snisid -- alembic upgrade head 2>/dev/null || {
    log "ERREUR: Migration échouée, rollback..."
    exit 1
}

# 5. Update Docker images
log "[5/9] Mise à jour images..."
kubectl set image deployment/snisid-backend -n snisid \
    backend=snisid-backend:${SNISID_VERSION} --record

# 6. Update Helm charts
log "[6/9] Mise à jour Helm..."
helm upgrade --install snisid ./helm-charts/snisid --namespace snisid

# 7. Health check
log "[7/9] Tests de santé..."
sleep 30
kubectl wait pods --all -n snisid --for=condition=Ready --timeout=120s || {
    log "Échec: rollback automatique..."
    kubectl rollout undo deployment/snisid-backend -n snisid
    exit 1
}

# 8. Cleanup
log "[8/9] Nettoyage..."
rm -f /tmp/snisid-update.tar.gz /tmp/snisid-update.tar.gz.sig

log "[9/9] Mise à jour terminée ✓"
