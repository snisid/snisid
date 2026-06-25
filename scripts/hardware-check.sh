#!/usr/bin/env bash
set -euo pipefail

GREEN='\033[0;32m'
RED='\033[0;31m'
YELLOW='\033[1;33m'
BOLD='\033[1m'
NC='\033[0m'

check_item() {
    local name="$1" current="$2" min_req="$3" recommended="$4" unit="$5"
    local status icon

    if [ "$current" -ge "$recommended" ]; then
        status="${GREEN}OPTIMAL${NC}"
        icon="✅"
    elif [ "$current" -ge "$min_req" ]; then
        status="${YELLOW}MINIMUM${NC}"
        icon="⚠️"
    else
        status="${RED}INSUFFISANT${NC}"
        icon="❌"
    fi

    printf "  ${icon} %-30s %8s %s  (min: %s%s, rec: %s%s)  [%s]\n" \
        "$name" "$current" "$unit" "$min_req" "$unit" "$recommended" "$unit" "$status"
}

echo ""
echo "  ════════════════════════════════════════════════════"
echo "  SNISID — Vérification de Compatibilité Matérielle"
echo "  ════════════════════════════════════════════════════"
echo ""

cpu_cores=$(nproc)
check_item "CPU (Cœurs)" "$cpu_cores" 4 8 ""

total_ram_mb=$(grep MemTotal /proc/meminfo | awk '{printf "%d", $2/1024}')
check_item "RAM (MB)" "$total_ram_mb" 8192 32768 "MB"

disk_gb=$(df -BG /var/lib/snisid 2>/dev/null | awk 'NR==2{print $4}' | tr -d 'G')
disk_gb=${disk_gb:-$(df -BG / | awk 'NR==2{print $4}' | tr -d 'G')}
check_item "Espace Disque (GB)" "$disk_gb" 100 500 "GB"

arch=$(uname -m)
if [ "$arch" = "x86_64" ]; then
    echo "  ✅ Architecture: ${arch}"
else
    echo "  ❌ Architecture: ${arch} (x86_64 requis)"
fi

if grep -q vmx /proc/cpuinfo 2>/dev/null || grep -q svm /proc/cpuinfo 2>/dev/null; then
    echo "  ✅ Virtualisation CPU: Supportée"
else
    echo "  ⚠️  Virtualisation CPU: Non détectée (recommandée pour K3s)"
fi

if ip link show | grep -q "state UP"; then
    echo "  ✅ Réseau: Interface active détectée"
    ip -4 addr show | grep "inet " | awk '{printf "      → %s (%s)\n", $2, $NF}'
else
    echo "  ❌ Réseau: Aucune interface active"
fi

if command -v nvidia-smi &>/dev/null; then
    gpu_name=$(nvidia-smi --query-gpu=name --format=csv,noheader 2>/dev/null | head -1)
    gpu_mem=$(nvidia-smi --query-gpu=memory.total --format=csv,noheader 2>/dev/null | head -1)
    echo "  ✅ GPU: ${gpu_name} (${gpu_mem}) — Recommandé pour biométrie"
else
    echo "  ℹ️  GPU: Non détecté (optionnel, pour moteur biométrique AFIS/FRVT)"
fi

echo ""
echo "  ─── Système d'Exploitation ───"
if [ -f /etc/os-release ]; then
    . /etc/os-release
    echo "  OS: ${PRETTY_NAME}"
else
    echo "  OS: $(uname -s) $(uname -r)"
fi
echo ""
echo "  ════════════════════════════════════════════════════"
