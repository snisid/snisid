#!/usr/bin/env bash
# ══════════════════════════════════════════════════════════════════
# SNISID — Installation Orchestrator
# Déploie l'ensemble du stack SNISID sur un serveur Ubuntu 24.04
# ══════════════════════════════════════════════════════════════════
set -euo pipefail

# ─── Variables ───────────────────────────────────────────────────
SNISID_DIR="/opt/snisid"
HELM_REPO_DIR="${SNISID_DIR}/helm-charts"
SNISID_NAMESPACE="snisid"
SNISID_VERSION="${SNISID_VERSION:-1.0.0}"
KUBECONFIG="/etc/rancher/k3s/k3s.yaml"
LOG_FILE="/var/log/snisid-install.log"

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
GOLD='\033[38;5;178m'
NC='\033[0m'

# ─── Logging ─────────────────────────────────────────────────────
log() {
    local level="$1"; shift
    local msg="$*"
    local ts
    ts=$(date '+%Y-%m-%d %H:%M:%S')
    echo -e "${ts} [${level}] ${msg}" | tee -a "$LOG_FILE"
}

info()  { log "${GREEN}INFO${NC}"  "$*"; }
warn()  { log "${YELLOW}WARN${NC}"  "$*"; }
error() { log "${RED}ERROR${NC}" "$*"; }
step()  { echo ""; log "${GOLD}STEP${NC}"  "$*"; echo ""; }

# ─── Prerequisite Checks ─────────────────────────────────────────
check_prerequisites() {
    step "Vérification des prérequis système"

    if ! grep -q "Ubuntu 24" /etc/os-release 2>/dev/null; then
        warn "Ce script est optimisé pour Ubuntu 24.04 LTS"
    fi

    local total_ram
    total_ram=$(grep MemTotal /proc/meminfo | awk '{print int($2/1024)}')
    if [ "$total_ram" -lt 8192 ]; then
        error "RAM insuffisante: ${total_ram}MB (minimum requis: 8192MB)"
        exit 1
    fi
    info "RAM: ${total_ram}MB ✓"

    local cpu_cores
    cpu_cores=$(nproc)
    if [ "$cpu_cores" -lt 4 ]; then
        error "CPU insuffisant: ${cpu_cores} cœurs (minimum requis: 4)"
        exit 1
    fi
    info "CPU: ${cpu_cores} cœurs ✓"

    local disk_free
    disk_free=$(df -BG /var/lib/snisid 2>/dev/null | awk 'NR==2{print $4}' | tr -d 'G')
    if [ "${disk_free:-0}" -lt 100 ]; then
        error "Espace disque insuffisant: ${disk_free}GB (minimum requis: 100GB)"
        exit 1
    fi
    info "Disque: ${disk_free}GB disponible ✓"
}

# ─── Step 1: Install K3s ─────────────────────────────────────────
install_k3s() {
    step "Installation de K3s (Kubernetes léger)"

    if command -v k3s &>/dev/null; then
        info "K3s déjà installé, vérification de la version..."
        k3s --version
        return 0
    fi

    export INSTALL_K3S_EXEC="server --disable traefik --write-kubeconfig-mode 644 --tls-san ${SNISID_IP:-127.0.0.1}"
    export K3S_KUBECONFIG_MODE="644"

    curl -sfL https://get.k3s.io | sh -
    mkdir -p ~/.kube
    cp /etc/rancher/k3s/k3s.yaml ~/.kube/config
    chmod 600 ~/.kube/config

    info "Attente du démarrage de K3s..."
    local retries=0
    while ! kubectl get nodes 2>/dev/null; do
        sleep 5
        retries=$((retries + 1))
        if [ $retries -gt 60 ]; then
            error "K3s n'a pas démarré après 5 minutes"
            exit 1
        fi
    done
    info "K3s installé et fonctionnel ✓"
}

# ─── Step 2: Install Helm ────────────────────────────────────────
install_helm() {
    step "Installation de Helm 3"

    if command -v helm &>/dev/null; then
        info "Helm déjà installé: $(helm version --short 2>/dev/null)"
        return 0
    fi

    curl -fsSL https://raw.githubusercontent.com/helm/helm/main/scripts/get-helm-3 | bash
    info "Helm installé: $(helm version --short 2>/dev/null) ✓"
}

# ─── Step 3: Add Helm Repositories ────────────────────────────────
add_helm_repos() {
    step "Ajout des dépôts Helm"

    helm repo add bitnami https://charts.bitnami.com/bitnami 2>/dev/null || true
    helm repo add jetstack https://charts.jetstack.io 2>/dev/null || true
    helm repo add prometheus-community https://prometheus-community.github.io/helm-charts 2>/dev/null || true
    helm repo add grafana https://grafana.github.io/helm-charts 2>/dev/null || true
    helm repo add codecentric https://codecentric.github.io/helm-charts 2>/dev/null || true
    helm repo add istio https://istio-release.storage.googleapis.com/charts 2>/dev/null || true
    helm repo add neo4j https://neo4j.github.io/neo4j-helm 2>/dev/null || true
    helm repo add strimzi https://strimzi.io/charts/ 2>/dev/null || true
    helm repo update

    info "Dépôts Helm ajoutés ✓"
}

# ─── Step 4: Create Namespace ────────────────────────────────────
create_namespace() {
    step "Création du namespace SNISID"

    kubectl create namespace "$SNISID_NAMESPACE" 2>/dev/null || true
    kubectl label namespace "$SNISID_NAMESPACE" \
        app.kubernetes.io/name=snisid \
        app.kubernetes.io/version="$SNISID_VERSION" \
        --overwrite

    kubectl create namespace monitoring 2>/dev/null || true

    info "Namespace ${SNISID_NAMESPACE} créé ✓"
}

# ─── Step 5: Deploy PostgreSQL with Patroni ──────────────────────
deploy_postgresql() {
    step "Déploiement de PostgreSQL 16 + Patroni"

    local pg_password
    pg_password=$(openssl rand -base64 32)
    local replication_password
    replication_password=$(openssl rand -base64 32)

    kubectl create secret generic snisid-postgresql \
        --from-literal=postgresql-password="$pg_password" \
        --from-literal=replication-password="$replication_password" \
        --namespace="$SNISID_NAMESPACE" \
        --dry-run=client -o yaml | kubectl apply -f -

    helm upgrade --install postgresql bitnami/postgresql-ha \
        --namespace "$SNISID_NAMESPACE" \
        --set global.postgresql.auth.postgresPassword="$pg_password" \
        --set global.postgresql.auth.replicationPassword="$replication_password" \
        --set postgresql.replicaCount=1 \
        --set persistence.size=50Gi \
        --set persistence.storageClass=local-path \
        --set resources.requests.memory=2Gi \
        --set resources.requests.cpu=1 \
        --set resources.limits.memory=4Gi \
        --set resources.limits.cpu=2 \
        --wait --timeout 300s

    info "PostgreSQL déployé ✓"
}

# ─── Step 6: Deploy Neo4j ────────────────────────────────────────
deploy_neo4j() {
    step "Déploiement de Neo4j 5.x"

    local neo4j_password
    neo4j_password=$(openssl rand -base64 32)

    kubectl create secret generic snisid-neo4j \
        --from-literal=neo4j-password="$neo4j_password" \
        --namespace="$SNISID_NAMESPACE" \
        --dry-run=client -o yaml | kubectl apply -f -

    helm upgrade --install neo4j neo4j/neo4j \
        --namespace "$SNISID_NAMESPACE" \
        --set neo4j.edition=community \
        --set neo4j.password="$neo4j_password" \
        --set server.config.dbms.memory.heap.initial_size=2G \
        --set server.config.dbms.memory.heap.max_size=4G \
        --set server.config.dbms.connector.http.enabled=true \
        --set server.config.dbms.connector.https.enabled=true \
        --set volumes.data.persist=true \
        --set volumes.data.size=30Gi \
        --set resources.requests.memory=4Gi \
        --set resources.requests.cpu=1 \
        --wait --timeout 300s

    info "Neo4j déployé ✓"
}

# ─── Step 7: Deploy Redis ────────────────────────────────────────
deploy_redis() {
    step "Déploiement de Redis 7.x"

    helm upgrade --install redis bitnami/redis \
        --namespace "$SNISID_NAMESPACE" \
        --set auth.enabled=true \
        --set auth.password="$(openssl rand -base64 24)" \
        --set architecture=standalone \
        --set master.persistence.size=5Gi \
        --set resources.requests.memory=1Gi \
        --wait --timeout 120s

    info "Redis déployé ✓"
}

# ─── Step 8: Deploy Kafka (Strimzi) ──────────────────────────────
deploy_kafka() {
    step "Déploiement d'Apache Kafka via Strimzi"

    helm upgrade --install strimzi-operator strimzi/strimzi-kafka-operator \
        --namespace "$SNISID_NAMESPACE" \
        --set watchNamespaces[0]="$SNISID_NAMESPACE" \
        --set logLevel=INFO \
        --wait --timeout 180s

    cat <<EOF | kubectl apply -n "$SNISID_NAMESPACE" -f -
apiVersion: kafka.strimzi.io/v1beta2
kind: Kafka
metadata:
  name: snisid-cluster
  labels:
    app: snisid
spec:
  kafka:
    version: 3.7.0
    replicas: 1
    listeners:
      - name: plain
        port: 9092
        type: internal
        tls: false
      - name: tls
        port: 9093
        type: internal
        tls: true
    config:
      offsets.topic.replication.factor: 1
      transaction.state.log.replication.factor: 1
      transaction.state.log.min.isr: 1
      default.replication.factor: 1
      min.insync.replicas: 1
    storage:
      type: jbod
      volumes:
        - id: 0
          type: persistent-claim
          size: 20Gi
          deleteClaim: false
  zookeeper:
    replicas: 1
    storage:
      type: persistent-claim
      size: 5Gi
      deleteClaim: false
  entityOperator:
    topicOperator: {}
    userOperator: {}
EOF

    info "Kafka déployé (attente du cluster)..."
    kubectl wait kafka/snisid-cluster -n "$SNISID_NAMESPACE" --for=condition=Ready --timeout=300s || \
        warn "Kafka cluster en cours de création (peut prendre plusieurs minutes)"
}

# ─── Step 9: Deploy Keycloak ─────────────────────────────────────
deploy_keycloak() {
    step "Déploiement de Keycloak 24 (IAM)"

    local kc_admin_password
    kc_admin_password=$(openssl rand -base64 24)
    local kc_db_password
    kc_db_password=$(openssl rand -base64 24)

    kubectl create secret generic snisid-keycloak \
        --from-literal=admin-password="$kc_admin_password" \
        --from-literal=postgres-password="$kc_db_password" \
        --namespace="$SNISID_NAMESPACE" \
        --dry-run=client -o yaml | kubectl apply -f -

    helm upgrade --install keycloak codecentric/keycloak \
        --namespace "$SNISID_NAMESPACE" \
        --set auth.adminUser=admin \
        --set auth.adminPassword="$kc_admin_password" \
        --set postgresql.enabled=true \
        --set postgresql.auth.password="$kc_db_password" \
        --set postgresql.auth.database=keycloak \
        --set postgresql.primary.persistence.size=5Gi \
        --set replicas=1 \
        --set resources.requests.memory=1Gi \
        --set resources.requests.cpu=500m \
        --set proxy=edge \
        --set httpRelativePath=/auth \
        --wait --timeout 300s

    echo "KEYCLOAK_ADMIN_PASSWORD=${kc_admin_password}" >> "${SNISID_DIR}/.credentials"

    info "Keycloak déployé ✓"
}

# ─── Step 10: Deploy Monitoring Stack ─────────────────────────────
deploy_monitoring() {
    step "Déploiement de Prometheus + Grafana + Loki"

    helm upgrade --install kube-prometheus-stack prometheus-community/kube-prometheus-stack \
        --namespace monitoring \
        --set prometheus.prometheusSpec.retention=30d \
        --set prometheus.prometheusSpec.storageSpec.volumeClaimTemplate.spec.resources.requests.storage=30Gi \
        --set grafana.adminPassword="$(openssl rand -base16 16)" \
        --set grafana.persistence.enabled=true \
        --set grafana.persistence.size=5Gi \
        --set defaultRules.create=true \
        --set alertmanager.enabled=true \
        --wait --timeout 300s

    helm upgrade --install loki grafana/loki \
        --namespace monitoring \
        --set loki.auth_enabled=false \
        --set loki.commonConfig.replication_factor=1 \
        --set singleBinary.replicas=1 \
        --set storage.type=filesystem \
        --wait --timeout 120s

    helm upgrade --install promtail grafana/promtail \
        --namespace monitoring \
        --set config.clients[0].url=http://loki:3100/loki/api/v1/push \
        --wait --timeout 120s

    info "Stack de surveillance déployé ✓"
}

# ─── Step 11: Build and Deploy SNISID Backend ─────────────────────
deploy_backend() {
    step "Construction et déploiement du backend SNISID (FastAPI)"

    docker build -t snisid-backend:${SNISID_VERSION} \
        -f "${SNISID_DIR}/backend/Dockerfile" \
        "${SNISID_DIR}/backend/"

    k3s ctr images import snisid-backend:${SNISID_VERSION} || \
        docker save snisid-backend:${SNISID_VERSION} | \
        k3s ctr images import -

    cat <<EOF | kubectl apply -n "$SNISID_NAMESPACE" -f -
apiVersion: apps/v1
kind: Deployment
metadata:
  name: snisid-backend
  labels:
    app: snisid-backend
spec:
  replicas: 2
  selector:
    matchLabels:
      app: snisid-backend
  template:
    metadata:
      labels:
        app: snisid-backend
    spec:
      containers:
        - name: backend
          image: snisid-backend:${SNISID_VERSION}
          ports:
            - containerPort: 8000
          env:
            - name: DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: snisid-postgresql
                  key: postgresql-password
            - name: NEO4J_URI
              value: "bolt://neo4j:7687"
            - name: KAFKA_BOOTSTRAP_SERVERS
              value: "snisid-cluster-kafka-bootstrap:9092"
            - name: REDIS_URL
              value: "redis://redis-master:6379"
            - name: KEYCLOAK_URL
              value: "http://keycloak:8080/auth"
          resources:
            requests:
              memory: 512Mi
              cpu: 250m
            limits:
              memory: 2Gi
              cpu: 1
          livenessProbe:
            httpGet:
              path: /health
              port: 8000
            initialDelaySeconds: 30
            periodSeconds: 10
          readinessProbe:
            httpGet:
              path: /health/ready
              port: 8000
            initialDelaySeconds: 15
            periodSeconds: 5
---
apiVersion: v1
kind: Service
metadata:
  name: snisid-backend
spec:
  selector:
    app: snisid-backend
  ports:
    - port: 8000
      targetPort: 8000
  type: ClusterIP
EOF

    kubectl rollout status deployment/snisid-backend -n "$SNISID_NAMESPACE" --timeout=180s
    info "Backend déployé ✓"
}

# ─── Step 12: Build and Deploy SNISID Frontend ────────────────────
deploy_frontend() {
    step "Construction et déploiement du frontend SNISID (React)"

    docker build -t snisid-frontend:${SNISID_VERSION} \
        -f "${SNISID_DIR}/frontend/Dockerfile" \
        "${SNISID_DIR}/frontend/"

    k3s ctr images import snisid-frontend:${SNISID_VERSION} || \
        docker save snisid-frontend:${SNISID_VERSION} | \
        k3s ctr images import -

    cat <<EOF | kubectl apply -n "$SNISID_NAMESPACE" -f -
apiVersion: apps/v1
kind: Deployment
metadata:
  name: snisid-frontend
  labels:
    app: snisid-frontend
spec:
  replicas: 2
  selector:
    matchLabels:
      app: snisid-frontend
  template:
    metadata:
      labels:
        app: snisid-frontend
    spec:
      containers:
        - name: frontend
          image: snisid-frontend:${SNISID_VERSION}
          ports:
            - containerPort: 80
          resources:
            requests:
              memory: 128Mi
              cpu: 100m
            limits:
              memory: 256Mi
              cpu: 500m
          livenessProbe:
            httpGet:
              path: /
              port: 80
            initialDelaySeconds: 10
            periodSeconds: 10
EOF

    cat <<EOF | kubectl apply -n "$SNISID_NAMESPACE" -f -
apiVersion: v1
kind: Service
metadata:
  name: snisid-frontend
spec:
  selector:
    app: snisid-frontend
  ports:
    - port: 80
      targetPort: 80
  type: ClusterIP
EOF

    kubectl rollout status deployment/snisid-frontend -n "$SNISID_NAMESPACE" --timeout=120s
    info "Frontend déployé ✓"
}

# ─── Step 13: Deploy Kong API Gateway ─────────────────────────────
deploy_gateway() {
    step "Déploiement de Kong API Gateway"

    helm repo add kong https://charts.konghq.com 2>/dev/null || true
    helm repo update

    helm upgrade --install kong kong/kong \
        --namespace "$SNISID_NAMESPACE" \
        --set ingressController.enabled=true \
        --set ingressController.installCRDs=false \
        --set proxy.type=LoadBalancer \
        --set proxy.http.enabled=true \
        --set proxy.tls.enabled=true \
        --set admin.enabled=true \
        --set admin.type=ClusterIP \
        --set postgresql.enabled=false \
        --set env.database=off \
        --wait --timeout 180s

    info "Kong API Gateway déployé ✓"
}

# ─── Step 14: Wait for All Pods ──────────────────────────────────
wait_for_ready() {
    step "Vérification de tous les pods SNISID"

    info "Attente que tous les pods soient Ready..."
    kubectl wait pods --all -n "$SNISID_NAMESPACE" --for=condition=Ready \
        --timeout=600s || true

    echo ""
    kubectl get pods -n "$SNISID_NAMESPACE" -o wide
    echo ""
}

# ─── Step 15: Display Access Information ──────────────────────────
display_summary() {
    step "Installation SNISID terminée avec succès"

    local ip_addr
    ip_addr=$(hostname -I | awk '{print $1}')
    local keycloak_pw
    keycloak_pw=$(grep KEYCLOAK_ADMIN_PASSWORD "${SNISID_DIR}/.credentials" 2>/dev/null | cut -d= -f2)

    cat <<EOF

 ╔═══════════════════════════════════════════════════════════════╗
 ║                                                               ║
 ║   ██████╗ ██████╗  ██████╗ ███╗   ███╗██████╗ ██╗   ██╗███╗   ███╗
 ║  ██╔════╝██╔═══██╗██╔═══██╗████╗ ████║██╔══██╗██║   ██║████╗ ████║
 ║  ██║     ██║   ██║██║   ██║██╔████╔██║██████╔╝██║   ██║██╔████╔██║
 ║  ██║     ██║   ██║██║   ██║██║╚██╔╝██║██╔═══╝ ██║   ██║██║╚██╔╝██║
 ║  ╚██████╗╚██████╔╝╚██████╔╝██║ ╚═╝ ██║██║     ╚██████╔╝██║ ╚═╝ ██║
 ║   ╚═════╝ ╚═════╝  ╚═════╝ ╚═╝     ╚═╝╚═╝      ╚═════╝ ╚═╝     ╚═╝
 ║                                                               ║
 ║  SYSTÈME NATIONAL D'IDENTIFICATION — RÉPUBLIQUE D'HAÏTI        ║
 ║                                                               ║
 ╚═══════════════════════════════════════════════════════════════╝

  🌐  Accès Principal:
     https://${ip_addr}

  📊  Grafana (Surveillance):
     https://${ip_addr}:3000

  🔐  Keycloak (Administration IAM):
     https://${ip_addr}/auth
     Utilisateur: admin
     Mot de passe: ${keycloak_pw}

  ⚙️  Kong (API Gateway Admin):
     http://kong-admin.${SNISID_NAMESPACE}.svc.cluster.local:8001

  📋  Logs d'installation:
     ${LOG_FILE}

  ⚠️  IMPORTANT: Sauvegardez les identifiants ci-dessus.
     Ils ne seront pas affichés à nouveau.

EOF
}

# ─── Main Execution ───────────────────────────────────────────────
main() {
    echo "" | tee -a "$LOG_FILE"
    echo "══════════════════════════════════════════════════" | tee -a "$LOG_FILE"
    echo "  SNISID INSTALLATEUR — v${SNISID_VERSION}" | tee -a "$LOG_FILE"
    echo "  $(date '+%Y-%m-%d %H:%M:%S')" | tee -a "$LOG_FILE"
    echo "══════════════════════════════════════════════════" | tee -a "$LOG_FILE"
    echo "" | tee -a "$LOG_FILE"

    check_prerequisites
    install_k3s
    install_helm
    add_helm_repos
    create_namespace
    deploy_postgresql
    deploy_neo4j
    deploy_redis
    deploy_kafka
    deploy_keycloak
    deploy_monitoring
    deploy_backend
    deploy_frontend
    deploy_gateway
    wait_for_ready
    display_summary
}

main "$@"
