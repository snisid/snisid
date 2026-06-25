#!/usr/bin/env bash
set -euo pipefail

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

echo -e "${RED}════════════════════════════════════════════${NC}"
echo -e "${RED}  SNISID — ROLLBACK COMPLET${NC}"
echo -e "${RED}  ⚠️  Cette opération est IRRÉVERSIBLE${NC}"
echo -e "${RED}════════════════════════════════════════════${NC}"
echo ""
read -p "  Êtes-vous sûr de vouloir supprimer SNISID ? (tapez OUI pour confirmer) : " confirm

if [ "$confirm" != "OUI" ]; then
    echo "Annulé."
    exit 0
fi

NAMESPACE="snisid"

echo -e "\n${YELLOW}[1/8] Suppression des déploiements K8s...${NC}"
kubectl delete namespace "$NAMESPACE" --ignore-not-found --wait=false 2>/dev/null || true

echo -e "${YELLOW}[2/8] Suppression de l'espace de surveillance...${NC}"
kubectl delete namespace monitoring --ignore-not-found --wait=false 2>/dev/null || true

echo -e "${YELLOW}[3/8] Suppression des volumes persistants...${NC}"
kubectl get pvc -A -o name 2>/dev/null | grep -i snisid | while read -r pvc; do
    echo "  Suppression: $pvc"
    kubectl delete "$pvc" --ignore-not-found --wait=false 2>/dev/null || true
done

echo -e "${YELLOW}[4/8] Suppression de Helm...${NC}"
helm list -A 2>/dev/null | tail -n +2 | awk '{print $1}' | while read -r release; do
    ns=$(helm list -n "$NAMESPACE" -o json 2>/dev/null | jq -r ".[] | select(.name==\"$release\") | .namespace" 2>/dev/null)
    ns=${ns:-default}
    echo "  Suppression Helm release: $release (ns: $ns)"
    helm uninstall "$release" -n "$ns" --wait=false 2>/dev/null || true
done

echo -e "${YELLOW}[5/8] Nettoyage des CRDs Strimzi...${NC}"
kubectl delete crd kafkas.kafka.strimzi.io --ignore-not-found 2>/dev/null || true
kubectl delete crd kafkatopics.kafka.strimzi.io --ignore-not-found 2>/dev/null || true

echo -e "${YELLOW}[6/8] Suppression de K3s...${NC}"
if command -v k3s-uninstall &>/dev/null; then
    /usr/local/bin/k3s-uninstall.sh 2>/dev/null || true
    echo "  K3s supprimé"
fi

echo -e "${YELLOW}[7/8] Nettoyage des fichiers SNISID...${NC}"
rm -rf /etc/rancher/k3s
rm -rf /var/lib/rancher/k3s
rm -rf /opt/snisid
rm -rf /var/lib/snisid

echo -e "${YELLOW}[8/8] Suppression des paquets installés...${NC}"
apt-get remove -y --purge k3s helm 2>/dev/null || true

echo ""
echo -e "${GREEN}════════════════════════════════════════════${NC}"
echo -e "${GREEN}  ROLLBACK TERMINÉ${NC}"
echo -e "${GREEN}  Tous les composants SNISID ont été supprimés${NC}"
echo -e "${GREEN}════════════════════════════════════════════${NC}"
