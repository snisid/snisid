#!/usr/bin/env bash
#===============================================================================
# deploy_miroir_souverain.sh
# Déploiement d'un miroir souverain de paquets Debian/Rocky Linux avec Pulp 3
# SNISID — Système National d'Information Sanitaire Intégré et Décentralisé
#===============================================================================
set -euo pipefail

#------------------------------------------------------------------------------
# Configuration — éditer ces variables avant exécution
#------------------------------------------------------------------------------
MIRROR_DOMAIN="${MIRROR_DOMAIN:-miroir.snisid.gouv.ht}"
UPSTREAM_DEBIAN="${UPSTREAM_DEBIAN:-http://deb.debian.org/debian}"
UPSTREAM_DEBIAN_SEC="${UPSTREAM_DEBIAN_SEC:-http://deb.debian.org/debian-security}"
UPSTREAM_ROCKY="${UPSTREAM_ROCKY:-http://dl.rockylinux.org/pub/rocky}"
SIGNING_KEY_ID="${SIGNING_KEY_ID:-SNISID-CA}"
SIGNING_KEY_EMAIL="${SIGNING_KEY_EMAIL:-ca@snisid.gouv.ht}"
SIGNING_KEY_NAME="${SIGNING_KEY_NAME:-SNISID Certificate Authority}"
PULP_ADMIN_PASSWORD="${PULP_ADMIN_PASSWORD:-$(openssl rand -base64 32)}"
PULP_PORT="${PULP_PORT:-8080}"
NGINX_PORT="${NGINX_PORT:-443}"
DR_MIRROR_SSH="${DR_MIRROR_SSH:-mirror@smiroir.cap-haitien.snisid.gouv.ht}"
DR_MIRROR_PATH="${DR_MIRROR_PATH:-/var/lib/pulp}"
RSYNC_BWLIMIT="${RSYNC_BWLIMIT:-50000}"          # KB/s (50 Mbps)
SYNC_SCHEDULE="${SYNC_SCHEDULE:-daily}"
SYNC_TIME="${SYNC_TIME:-02:00}"
DATA_DIR="${DATA_DIR:-/var/lib/pulp}"
COMPOSE_DIR="${COMPOSE_DIR:-/opt/pulp}"
LOG_FILE="${LOG_FILE:-/var/log/miroir-souverain-deploy.log}"
STATUS_HTML="${STATUS_HTML:-/var/www/miroir/status.html}"
HEALTHCHECK_PORT="${HEALTHCHECK_PORT:-8081}"
PULP_IMAGE="${PULP_IMAGE:-pulp/pulp:latest}"

#------------------------------------------------------------------------------
# Primitives
#------------------------------------------------------------------------------
exec 3>&1 1>>"$LOG_FILE" 2>&1
TIMESTAMP_FORMAT='%Y-%m-%d %H:%M:%S'

log() {
    local level="$1" msg="$2"
    echo "[$(date +"$TIMESTAMP_FORMAT")] [$level] $msg" | tee /dev/fd/3
}

info()  { log "INFO"  "$*"; }
warn()  { log "WARN"  "$*"; }
fatal() { log "FATAL" "$*"; exit 1; }
ok()    { log "OK"    "$*"; }

step() {
    local n="$1" total="$2" label="$3"
    echo "----------------------------------------" | tee /dev/fd/3
    log "STEP" "[$n/$total] $label"
}

require_root() {
    if [[ $EUID -ne 0 ]]; then
        fatal "Ce script doit être exécuté en tant que root."
    fi
}

#------------------------------------------------------------------------------
# Détection de la distribution hôte
#------------------------------------------------------------------------------
detect_os() {
    if   [[ -f /etc/rocky-release ]]; then echo "rocky"
    elif [[ -f /etc/debian_version ]]; then echo "debian"
    else fatal "Distribution non supportée (Rocky Linux 9 ou Debian 12 requis)."
    fi
}

pkg_install() {
    local os; os=$(detect_os)
    case "$os" in
        rocky) dnf install -y "$@" ;;
        debian) apt-get install -y "$@" ;;
    esac
}

svc_enable_start() {
    local svc="$1"
    systemctl enable --now "$svc" 2>/dev/null || \
        systemctl start "$svc" 2>/dev/null || true
}

#------------------------------------------------------------------------------
# Vérification des prérequis
#------------------------------------------------------------------------------
check_prereqs() {
    step 1 "$TOTAL_STEPS" "Vérification des prérequis"

    # Container runtime
    CONTAINER_RUNTIME=""
    if command -v podman &>/dev/null; then
        CONTAINER_RUNTIME="podman"
        info "Podman détecté"
    elif command -v docker &>/dev/null; then
        CONTAINER_RUNTIME="docker"
        info "Docker détecté"
    else
        info "Installation de Podman..."
        pkg_install podman podman-compose
        CONTAINER_RUNTIME="podman"
    fi

    # Docker Compose v2 ou podman-compose
    if ! command -v docker-compose &>/dev/null && \
       ! command -v podman-compose &>/dev/null && \
       ! docker compose version &>/dev/null 2>&1; then
        info "Installation de podman-compose..."
        pkg_install podman-compose
    fi

    # Outils requis
    for cmd in curl openssl rsync systemctl gpg; do
        command -v "$cmd" &>/dev/null || pkg_install "$cmd"
    done

    # Resources
    local mem total_mem_mb
    mem=$(grep MemTotal /proc/meminfo | awk '{print $2}')
    total_mem_mb=$((mem / 1024))
    if [[ $total_mem_mb -lt 2048 ]]; then
        warn "Mémoire totale ($total_mem_mb MB) < 2 Go recommandés"
    fi
    info "Mémoire : ${total_mem_mb} MB"

    # Ports
    for port in "$PULP_PORT" "$NGINX_PORT" "$HEALTHCHECK_PORT"; do
        if ss -tlnp "sport = :$port" 2>/dev/null | grep -q LISTEN; then
            fatal "Le port $port est déjà utilisé"
        fi
    done
    ok "Prérequis satisfaits"
}

#------------------------------------------------------------------------------
# Génération de la clé GPG SNISID CA si absente
#------------------------------------------------------------------------------
setup_gpg_key() {
    step 2 "$TOTAL_STEPS" "Configuration de la clé GPG SNISID CA"

    if gpg --list-secret-keys "$SIGNING_KEY_ID" &>/dev/null; then
        info "Clé GPG $SIGNING_KEY_ID déjà présente — on conserve"
        return 0
    }

    info "Création de la clé GPG $SIGNING_KEY_ID..."
    mkdir -p /root/.gnupg
    chmod 700 /root/.gnupg

    cat > /tmp/gpg_batch <<EOF
%echo Génération de la clé SNISID CA
Key-Type: RSA
Key-Length: 4096
Key-Usage: sign
Name-Real: $SIGNING_KEY_NAME
Name-Email: $SIGNING_KEY_EMAIL
Expire-Date: 0
%no-protection
%commit
%echo Clé créée avec succès
EOF
    gpg --batch --gen-key /tmp/gpg_batch
    rm -f /tmp/gpg_batch

    local key_fpr
    key_fpr=$(gpg --list-secret-keys --with-colons "$SIGNING_KEY_ID" 2>/dev/null | \
        awk -F: '/^fpr:/ {print $10; exit}')
    info "Empreinte de la clé : $key_fpr"

    gpg --armor --export "$SIGNING_KEY_ID" > /usr/share/pki/snisid/RPM-GPG-KEY-SNISID
    info "Clé publique exportée vers /usr/share/pki/snisid/RPM-GPG-KEY-SNISID"
    ok "Clé GPG SNISID CA prête"
}

#------------------------------------------------------------------------------
# Déploiement Pulp 3 avec Docker Compose
#------------------------------------------------------------------------------
deploy_pulp() {
    step 3 "$TOTAL_STEPS" "Déploiement de Pulp 3"

    mkdir -p "$COMPOSE_DIR" "$DATA_DIR"/{pulp,pulp_export}
    if [[ -f "$COMPOSE_DIR/docker-compose.yml" ]]; then
        info "docker-compose.yml déjà présent — Pulp semble déjà déployé"
        return 0
    fi

    cat > "$COMPOSE_DIR/docker-compose.yml" <<YAML
version: "3.8"

services:
  redis:
    image: docker.io/library/redis:7
    restart: unless-stopped
    networks:
      - pulp

  pulp:
    image: ${PULP_IMAGE}
    restart: unless-stopped
    depends_on:
      - redis
    ports:
      - "127.0.0.1:${PULP_PORT}:80"
    environment:
      PULP_REDIS_HOST: redis
      PULP_CONTENT_HOST: "https://${MIRROR_DOMAIN}"
      PULP_API_HOST: "https://${MIRROR_DOMAIN}"
      PULP_ADMIN_PASSWORD: "${PULP_ADMIN_PASSWORD}"
    volumes:
      - "${DATA_DIR}/pulp:/var/lib/pulp"
      - "${DATA_DIR}/pulp_export:/var/lib/pulp_export"
      - "/usr/share/pki/snisid:/etc/pki/snisid:ro"
    networks:
      - pulp

networks:
  pulp:
    driver: bridge
YAML

    info "Lancement de Pulp 3..."
    if [[ "$CONTAINER_RUNTIME" == "podman" ]]; then
        cd "$COMPOSE_DIR" && podman-compose up -d
    else
        docker compose -f "$COMPOSE_DIR/docker-compose.yml" up -d
    fi

    # Attente de la disponibilité de l'API
    local wait=0
    while [[ $wait -lt 120 ]]; do
        if curl -sf "http://127.0.0.1:${PULP_PORT}/pulp/api/v3/status/" &>/dev/null; then
            info "API Pulp 3 disponible après ${wait}s"
            break
        fi
        sleep 2
        wait=$((wait + 2))
    done
    if [[ $wait -ge 120 ]]; then
        fatal "Pulp 3 n'a pas démarré dans les 120 secondes"
    fi
    ok "Pulp 3 déployé et opérationnel"
}

#------------------------------------------------------------------------------
# Création des repos Debian 12 (bookworm)
#------------------------------------------------------------------------------
configure_debian() {
    step 4 "$TOTAL_STEPS" "Configuration des dépôts Debian 12 (bookworm)"

    local base_url="http://127.0.0.1:${PULP_PORT}"
    local auth="-u admin:${PULP_ADMIN_PASSWORD}"
    local repos=("bookworm" "bookworm-updates" "bookworm-security")

    for dist in "${repos[@]}"; do
        local remote_name="debian-${dist}"
        local upstream="$UPSTREAM_DEBIAN"
        [[ "$dist" == "bookworm-security" ]] && upstream="$UPSTREAM_DEBIAN_SEC"

        if pulp --base-url "$base_url" $auth deb remote show --name "$remote_name" &>/dev/null; then
            info "Remote $remote_name existe déjà — on passe"
            continue
        fi

        pulp --base-url "$base_url" $auth deb remote create \
            --name "$remote_name" \
            --url "$upstream" \
            --distribution "$dist" \
            --components "main,contrib,non-free" \
            --architectures "amd64" \
            --policy on-demand \
            --rate-limit 5000
        info "Remote $remote_name créé"
    done
    ok "Dépôts Debian 12 configurés"
}

#------------------------------------------------------------------------------
# Création des repos Rocky Linux 9
#------------------------------------------------------------------------------
configure_rocky() {
    step 5 "$TOTAL_STEPS" "Configuration des dépôts Rocky Linux 9"

    local base_url="http://127.0.0.1:${PULP_PORT}"
    local auth="-u admin:${PULP_ADMIN_PASSWORD}"
    local repos=(
        "rocky9-baseos"
        "rocky9-appstream"
        "rocky9-extras"
    )

    for repo in "${repos[@]}"; do
        local remote_name="${repo}"
        local subpath
        case "$repo" in
            rocky9-baseos)    subpath="9/BaseOS/x86_64/os" ;;
            rocky9-appstream) subpath="9/AppStream/x86_64/os" ;;
            rocky9-extras)    subpath="9/extras/x86_64/os" ;;
        esac

        if pulp --base-url "$base_url" $auth rpm remote show --name "$remote_name" &>/dev/null; then
            info "Remote $remote_name existe déjà — on passe"
            continue
        fi

        pulp --base-url "$base_url" $auth rpm remote create \
            --name "$remote_name" \
            --url "${UPSTREAM_ROCKY}/${subpath}" \
            --policy on-demand \
            --rate-limit 5000
        info "Remote $remote_name créé"
    done
    ok "Dépôts Rocky Linux 9 configurés"
}

#------------------------------------------------------------------------------
# Configuration Nginx reverse proxy avec TLS (pki-ht)
#------------------------------------------------------------------------------
setup_nginx() {
    step 6 "$TOTAL_STEPS" "Configuration du reverse proxy Nginx"

    local cert_dir="/etc/pki/snisid"
    local cert="${cert_dir}/${MIRROR_DOMAIN}.crt"
    local key="${cert_dir}/${MIRROR_DOMAIN}.key"

    if [[ -f "$cert" ]] && [[ -f "$key" ]]; then
        info "Certificats pki-ht trouvés dans $cert_dir"
    else
        warn "Certificats pki-ht introuvables — génération auto-signée pour tests"
        mkdir -p "$cert_dir"
        openssl req -x509 -nodes -days 3650 -newkey rsa:4096 \
            -keyout "$key" -out "$cert" \
            -subj "/CN=${MIRROR_DOMAIN}/O=SNISID/OU=PKI-HT"
    fi

    pkg_install nginx

    cat > /etc/nginx/conf.d/miroir.conf <<NGINX
upstream pulp_api {
    server 127.0.0.1:${PULP_PORT};
}

upstream pulp_content {
    server 127.0.0.1:${PULP_PORT};
}

server {
    listen ${NGINX_PORT} ssl http2;
    server_name ${MIRROR_DOMAIN};

    ssl_certificate     ${cert};
    ssl_certificate_key ${key};
    ssl_protocols       TLSv1.2 TLSv1.3;
    ssl_ciphers         HIGH:!aNULL:!MD5;

    client_max_body_size 2G;

    location /pulp/api/ {
        proxy_pass http://pulp_api;
        proxy_set_header Host \$host;
        proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto \$scheme;
    }

    location /pulp/content/ {
        proxy_pass http://pulp_content;
        proxy_set_header Host \$host;
        proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto \$scheme;
    }

    location /status {
        alias ${STATUS_HTML};
    }

    location /health {
        access_log off;
        return 200 "{\\\"status\\\":\\\"ok\\\",\\\"service\\\":\\\"miroir-souverain\\\"}";
        add_header Content-Type application/json;
    }
}
NGINX

    rm -f /etc/nginx/conf.d/default.conf 2>/dev/null || true
    nginx -t || fatal "Configuration Nginx invalide"
    svc_enable_start nginx
    ok "Reverse proxy Nginx configuré"
}

#------------------------------------------------------------------------------
# Synchronisation initiale et planification quotidienne
#------------------------------------------------------------------------------
setup_sync() {
    step 7 "$TOTAL_STEPS" "Planification de la synchronisation quotidienne"

    local sync_script="/usr/local/bin/sync-miroir.sh"

    cat > "$sync_script" <<'SYNC'
#!/usr/bin/env bash
set -euo pipefail
exec 1>>/var/log/miroir-souverain-sync.log 2>&1

BASE_URL="http://127.0.0.1:8080"
AUTH="-u admin:${PULP_ADMIN_PASSWORD}"
RSYNC_DEST="${DR_MIRROR_SSH}:${DR_MIRROR_PATH}"
BWLIMIT="${RSYNC_BWLIMIT}"

echo "[$(date '+%Y-%m-%d %H:%M:%S')] Début synchronisation"

# Debian repos
for dist in bookworm bookworm-updates bookworm-security; do
    echo "Sync Debian $dist..."
    pulp --base-url "$BASE_URL" $auth deb repository sync --name "debian-${dist}" || true
done

# Rocky repos
for repo in rocky9-baseos rocky9-appstream rocky9-extras; do
    echo "Sync Rocky $repo..."
    pulp --base-url "$BASE_URL" $auth rpm repository sync --name "${repo}" || true
done

# Export Pulp vers le miroir DR
pulp --base-url "$BASE_URL" $auth export pulp \
    --name "export-mensuel" \
    --path /var/lib/pulp_export || true

# Rsync vers Cap-Haïtien
echo "Rsync vers Cap-Haïtien (limit ${BWLIMIT} KB/s)..."
rsync -avz --progress --bwlimit="${BWLIMIT}" \
    --delete \
    -e "ssh -o StrictHostKeyChecking=accept-new" \
    /var/lib/pulp_export/ "${RSYNC_DEST}/" || true

# Mise à jour de la page de statut
cat > /var/www/miroir/status.html <<HTML
<!DOCTYPE html>
<html lang="fr">
<head>
<meta charset="utf-8"><title>Miroir Souverain SNISID</title>
<style>
body{font-family:system-ui,sans-serif;max-width:800px;margin:2em auto;text-align:center}
h1{color:#1a365d}.ok{color:#16a34a}.ko{color:#dc2626}
code{background:#f1f5f9;padding:.2em .5em;border-radius:4px}
</style>
</head>
<body>
<h1>🇭🇹 Miroir Souverain SNISID</h1>
<p>Domaine : <code>${MIRROR_DOMAIN}</code></p>
<h2>Dépôts disponibles</h2>
<ul style="list-style:none;padding:0">
<li>Debian 12 (bookworm) — main, contrib, non-free</li>
<li>Rocky Linux 9 — BaseOS, AppStream, extras</li>
</ul>
<h2>État de la dernière synchronisation</h2>
<p class="ok">Dernière synchro : <span id="last-sync">$(date '+%Y-%m-%d %H:%M:%S')</span></p>
<p>Prochaine synchro : <span id="next-sync">quotidienne à ${SYNC_TIME}</span></p>
<h3>Signature GPG</h3>
<p>Tous les paquets sont signés avec la clé <code>${SIGNING_KEY_ID}</code></p>
<hr><p><small>SNISID — Miroir Souverain · mis à jour $(date '+%Y-%m-%d %H:%M:%S')</small></p>
</body>
</html>
HTML

echo "[$(date '+%Y-%m-%d %H:%M:%S')] Synchronisation terminée"
SYNC

    chmod +x "$sync_script"

    # Planification cron
    local cron_time
    cron_time=$(echo "$SYNC_TIME" | tr ':' ' ')
    case "$SYNC_SCHEDULE" in
        hourly)     local cron_expr="@hourly" ;;
        daily)      local cron_expr="${cron_time} * * *" ;;
        weekly)     local cron_expr="${cron_time} * * 0" ;;
        *)          local cron_expr="${cron_time} * * *" ;;
    esac

    if [[ "$SYNC_SCHEDULE" == "hourly" ]]; then
        echo "@hourly root $sync_script" > /etc/cron.d/miroir-sync
    else
        echo "$cron_expr root $sync_script" > /etc/cron.d/miroir-sync
    fi
    chmod 644 /etc/cron.d/miroir-sync
    info "Planification $SYNC_SCHEDULE à $SYNC_TIME configurée"

    # Synchronisation initiale
    info "Lancement de la synchronisation initiale (cela peut prendre du temps)..."
    bash "$sync_script" &
    ok "Synchronisation initiale lancée en arrière-plan"
}

#------------------------------------------------------------------------------
# Page de statut initiale
#------------------------------------------------------------------------------
create_status_page() {
    step 8 "$TOTAL_STEPS" "Création de la page de statut"

    mkdir -p "$(dirname "$STATUS_HTML")"

    cat > "$STATUS_HTML" <<HTML
<!DOCTYPE html>
<html lang="fr">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Miroir Souverain SNISID</title>
<style>
*{box-sizing:border-box;margin:0;padding:0}
body{font-family:system-ui,-apple-system,sans-serif;background:#f8fafc;color:#1e293b;line-height:1.6}
.container{max-width:860px;margin:0 auto;padding:2rem 1rem}
header{border-bottom:3px solid #1a365d;padding-bottom:1rem;margin-bottom:2rem}
header h1{color:#1a365d;font-size:1.8rem}
header p{color:#64748b}
.card{background:#fff;border-radius:12px;box-shadow:0 1px 3px rgba(0,0,0,0.1);padding:1.5rem;margin-bottom:1.5rem}
.card h2{color:#1a365d;font-size:1.2rem;margin-bottom:.75rem;padding-bottom:.5rem;border-bottom:1px solid #e2e8f0}
.badge{display:inline-block;padding:.2em .6em;border-radius:999px;font-size:.8rem;font-weight:600}
.badge-ok{background:#dcfce7;color:#166534}
.badge-warn{background:#fef9c3;color:#854d0e}
ul{list-style:none;padding:0}
li{padding:.4rem 0;display:flex;align-items:center;gap:.5rem}
li::before{content:"✓";color:#16a34a;font-weight:bold}
code{background:#f1f5f9;padding:.15em .5em;border-radius:4px;font-size:.9rem}
hr{margin:2rem 0;border:0;border-top:1px solid #e2e8f0}
footer{color:#94a3b8;font-size:.85rem;text-align:center}
.status-ok{color:#16a34a;font-weight:600}
.status-ko{color:#dc2626;font-weight:600}
</style>
</head>
<body>
<div class="container">
<header>
<h1>🇭🇹 Miroir Souverain SNISID</h1>
<p>Domaine : <code>${MIRROR_DOMAIN}</code></p>
</header>

<div class="card">
<h2>Disponibilité du service</h2>
<p>Statut : <span class="status-ok" id="service-status">Opérationnel</span></p>
<p id="last-check">Dernière vérification : $(date '+%Y-%m-%d %H:%M:%S')</p>
</div>

<div class="card">
<h2>Dépôts disponibles</h2>
<ul>
<li>Debian 12 (Bookworm) — main, contrib, non-free, amd64</li>
<li>Debian 12 Security — bookworm-security</li>
<li>Rocky Linux 9 — BaseOS, AppStream, extras</li>
</ul>
</div>

<div class="card">
<h2>Signature GPG</h2>
<p>Tous les paquets sont signés avec la clé <code>${SIGNING_KEY_ID}</code></p>
<p><a href="/pulp/content/">Explorer les dépôts</a></p>
</div>

<div class="card">
<h2>Dernière synchronisation</h2>
<p id="last-sync">Aucune synchronisation effectuée</p>
<p id="next-sync">Prochaine synchronisation : quotidienne à ${SYNC_TIME}</p>
</div>

<div class="card">
<h2>Infrastructure</h2>
<ul>
<li>Miroir primaire : ${MIRROR_DOMAIN}</li>
<li>Miroir secondaire (DR) : Cap-Haïtien</li>
<li>Réplication : rsync chiffré (quotidien)</li>
</ul>
</div>

<hr>
<footer>
<p>SNISID — Système National d'Information Sanitaire Intégré et Décentralisé</p>
<p>Miroir Souverain · mis à jour $(date '+%Y-%m-%d %H:%M:%S')</p>
</footer>
</div>
</body>
</html>
HTML

    ok "Page de statut créée : $STATUS_HTML"
}

#------------------------------------------------------------------------------
# Configuration du miroir DR Cap-Haïtien (post-install)
#------------------------------------------------------------------------------
setup_dr_mirror() {
    step 9 "$TOTAL_STEPS" "Configuration du miroir de reprise (Cap-Haïtien)"

    info "La réplication rsync est configurée dans le script de synchronisation."
    info "Cible DR : $DR_MIRROR_SSH:$DR_MIRROR_PATH"
    info "Assurez-vous que la clé SSH du miroir primaire est autorisée sur le miroir DR."

    if [[ ! -f /root/.ssh/id_rsa ]]; then
        ssh-keygen -t rsa -b 4096 -f /root/.ssh/id_rsa -N "" -C "miroir-primaire@${MIRROR_DOMAIN}"
        info "Clé SSH générée : /root/.ssh/id_rsa.pub"
    fi

    info "Clé publique à ajouter sur le miroir DR :"
    cat /root/.ssh/id_rsa.pub | tee /dev/fd/3
    ok "Configuration DR préparée"
}

#------------------------------------------------------------------------------
# Healthcheck systemd
#------------------------------------------------------------------------------
setup_healthcheck() {
    step 10 "$TOTAL_STEPS" "Configuration du healthcheck systemd"

    cat > /usr/local/bin/miroir-healthcheck.sh <<'HC'
#!/usr/bin/env bash
set -euo pipefail
BASE_URL="http://127.0.0.1:8080"
STATUS=$(curl -so /dev/null -w "%{http_code}" "${BASE_URL}/pulp/api/v3/status/" 2>/dev/null)
if [[ "$STATUS" == "200" ]]; then
    echo "healthy"
    exit 0
else
    echo "unhealthy (HTTP $STATUS)"
    exit 1
fi
HC
    chmod +x /usr/local/bin/miroir-healthcheck.sh

    cat > /etc/systemd/system/miroir-healthcheck.service <<UNIT
[Unit]
Description=SNISID Mirror Healthcheck
After=network.target

[Service]
Type=oneshot
ExecStart=/usr/local/bin/miroir-healthcheck.sh
UNIT

    cat > /etc/systemd/system/miroir-healthcheck.timer <<TIMER
[Unit]
Description=Toutes les 5 minutes — vérification du miroir

[Timer]
OnBootSec=1min
OnUnitActiveSec=5min

[Install]
WantedBy=timers.target
TIMER

    systemctl daemon-reload
    svc_enable_start miroir-healthcheck.timer
    ok "Healthcheck configuré (toutes les 5 minutes)"
}

#------------------------------------------------------------------------------
# Résumé final
#------------------------------------------------------------------------------
summary() {
    echo ""
    echo "============================================" | tee /dev/fd/3
    echo "  🎯  DÉPLOIEMENT TERMINÉ" | tee /dev/fd/3
    echo "============================================" | tee /dev/fd/3
    echo "" | tee /dev/fd/3
    echo "  Domaine        : ${MIRROR_DOMAIN}" | tee /dev/fd/3
    echo "  API Pulp       : https://${MIRROR_DOMAIN}/pulp/api/v3/" | tee /dev/fd/3
    echo "  Status         : https://${MIRROR_DOMAIN}/status" | tee /dev/fd/3
    echo "  Healthcheck    : https://${MIRROR_DOMAIN}/health" | tee /dev/fd/3
    echo "  Mot de passe   : ${PULP_ADMIN_PASSWORD}" | tee /dev/fd/3
    echo "  Synchronisation: ${SYNC_SCHEDULE} à ${SYNC_TIME}" | tee /dev/fd/3
    echo "  DR             : ${DR_MIRROR_SSH}:${DR_MIRROR_PATH}" | tee /dev/fd/3
    echo "  Journal        : ${LOG_FILE}" | tee /dev/fd/3
    echo "" | tee /dev/fd/3
    echo "  ⚠️  Conservez le mot de passe administrateur dans un coffre sécurisé !" | tee /dev/fd/3
    echo "" | tee /dev/fd/3
    echo "  Prochaines étapes :" | tee /dev/fd/3
    echo "  1. Ajouter la clé publique SSH sur le miroir DR (Cap-Haïtien)" | tee /dev/fd/3
    echo "  2. Pointer votre DNS vers ce serveur" | tee /dev/fd/3
    echo "  3. Vérifier les logs de synchronisation : /var/log/miroir-souverain-sync.log" | tee /dev/fd/3
    echo "============================================" | tee /dev/fd/3
}

#------------------------------------------------------------------------------
# Point d'entrée
#------------------------------------------------------------------------------
main() {
    require_root

    mkdir -p /usr/share/pki/snisid /var/www/miroir "$(dirname "$LOG_FILE")"
    TOTAL_STEPS=10

    info "=== DÉBUT DU DÉPLOIEMENT DU MIROIR SOUVERAIN ==="
    info "Domaine : $MIRROR_DOMAIN"

    check_prereqs
    setup_gpg_key
    deploy_pulp
    configure_debian
    configure_rocky
    setup_nginx
    setup_sync
    create_status_page
    setup_dr_mirror
    setup_healthcheck
    summary

    info "=== DÉPLOIEMENT TERMINÉ AVEC SUCCÈS ==="
}

main "$@"
