#!/bin/bash
# Deploy rtacc (Realtime Task Chain Container) to Kubernetes cluster

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
NAMESPACE="rtacc"
ENABLE_PHASE_DAEMON=false
SCHEDULER_TYPE="fifo"
BENCHMARK="waters2019"
PHASE_PRESET="optimal"
PHASE_DAEMON_IMAGE="${PHASE_DAEMON_IMAGE:-ghcr.io/snu-rtos/rtacc:phase-daemon}"
TASK_MANIFEST_DIR=""
PHASE_CONFIG_FILE=""
TASKS=()

# Core assignments
declare -A CORE_ASSIGNMENTS=(
    [logger]="0"
    [20-detection-deployment.yaml]="2"
    [21-sfm-deployment.yaml]="3"
    [22-lane-deployment.yaml]="4"
    [23-lidar-grabber-deployment.yaml]="5"
    [24-canbus-polling-deployment.yaml]="6"
    [25-localization-deployment.yaml]="7"
    [26-ekf-deployment.yaml]="8"
    [27-planner-deployment.yaml]="9"
    [28-dasm-deployment.yaml]="10"
    [30-depth-estimation-deployment.yaml]="2"
    [31-slam-deployment.yaml]="3"
    [32-tsp-deployment.yaml]="4"
    [33-path-planning-deployment.yaml]="5"
    [34-mpc-deployment.yaml]="6"
    [40-2d-perception-deployment.yaml]="2"
    [41-3d-perception-deployment.yaml]="3"
    [42-perception-fusion-deployment.yaml]="4"
    [43-tracking-deployment.yaml]="5"
    [44-prediction-deployment.yaml]="6"
    [45-planning-deployment.yaml]="7"
    [46-control-deployment.yaml]="8"
    [47-localization-deployment.yaml]="9"
)

# Parse arguments
while [[ $# -gt 0 ]]; do
    case $1 in
        --phase-daemon)
            ENABLE_PHASE_DAEMON=true
            shift
            ;;
        --benchmark)
            BENCHMARK="$2"
            shift 2
            ;;
        --phase-preset)
            PHASE_PRESET="$2"
            case "$PHASE_PRESET" in zero-phase|optimal) ;; *) echo "Invalid phase preset: $PHASE_PRESET"; exit 1 ;; esac
            shift 2
            ;;
        --scheduler)
            SCHEDULER_TYPE="$2"
            case "$SCHEDULER_TYPE" in fifo|deadline) ;; *) echo "Invalid scheduler: $SCHEDULER_TYPE"; exit 1 ;; esac
            shift 2
            ;;
        *)
            echo "Unknown option: $1"
            echo "Usage: $0 [--phase-daemon] [--phase-preset zero-phase|optimal] [--scheduler fifo|deadline] [--benchmark waters2019|autonomous-robot|rtss2021]"
            exit 1
            ;;
    esac
done

if [ "$SCHEDULER_TYPE" = "deadline" ] && [ "${RTACC_ENABLE_EXPERIMENTAL_DEADLINE:-0}" != "1" ]; then
    echo "[ERROR] Deadline prototype is disabled; see docs/benchmark/SCHED_DEADLINE_KO.md"
    exit 1
fi

case "$BENCHMARK" in
    waters2019)
        TASKS=(detection sfm lane lidar-grabber canbus-polling localization ekf planner dasm)
        ;;
    autonomous-robot)
        TASKS=(depth-estimation slam tsp path-planning mpc)
        ;;
    rtss2021)
        TASKS=(2d-perception 3d-perception perception-fusion tracking prediction planning control localization)
        ;;
    *)
        echo "[ERROR] Invalid benchmark: $BENCHMARK"
        exit 1
        ;;
esac
PHASE_CONFIG_FILE="$PROJECT_ROOT/benchmark/config/benchmarks/$BENCHMARK/phases/$PHASE_PRESET.yaml"
TASK_MANIFEST_DIR="$SCRIPT_DIR/benchmarks/$BENCHMARK"

if [ "$SCHEDULER_TYPE" = "deadline" ]; then
    index=1
    for filename in "$TASK_MANIFEST_DIR"/*-deployment.yaml; do
        CORE_ASSIGNMENTS["$(basename "$filename")"]="$index"
        index=$((index + 1))
    done
    [ "$index" -le 10 ] || { echo "[ERROR] Deadline mode supports at most 9 task CPUs"; exit 1; }
fi

echo "=========================================="
echo "  rtacc Kubernetes Deployment"
echo "=========================================="
echo ""
echo "PROJECT_ROOT: $PROJECT_ROOT"
echo "Benchmark: $BENCHMARK"
echo "Phase preset: $PHASE_PRESET"
echo "Phase Daemon: $ENABLE_PHASE_DAEMON"
echo "Scheduler: $SCHEDULER_TYPE"
echo ""

# Check prerequisites
if ! command -v kubectl &> /dev/null; then
    echo "[ERROR] kubectl not found. Please install kubectl."
    exit 1
fi

# Check cluster connectivity
echo "Checking cluster connectivity..."
if ! kubectl cluster-info &> /dev/null; then
    echo "[ERROR] Could not connect to Kubernetes cluster"
    exit 1
fi

echo "[✓] Connected to cluster: $(kubectl config current-context)"
echo ""

# Step 1: Create namespace
echo "Step 1: Creating namespace '$NAMESPACE'..."
kubectl apply -f "$SCRIPT_DIR/00-namespace.yaml"
sleep 1

# Step 2: Create PV for config
echo ""
echo "Step 2: Creating PersistentVolume for config..."
echo "Note: PersistentVolume hostPath configured with PROJECT_ROOT=$PROJECT_ROOT"
export PROJECT_ROOT
perl -pe 's/\$PROJECT_ROOT/$ENV{PROJECT_ROOT}/g' "$SCRIPT_DIR/01-config-pv.yaml" | kubectl apply -f -
sleep 1

# Step 3: Create PVC
echo ""
echo "Step 3: Creating PersistentVolumeClaim..."
kubectl apply -f "$SCRIPT_DIR/02-config-pvc.yaml"
sleep 1

# Step 4: Create ConfigMap with global env
echo ""
echo "Step 4: Creating ConfigMap with global environment..."

# Create configmap with dynamic USE_PHASE_DAEMON value
use_phase_daemon_value="0"
if [ "$ENABLE_PHASE_DAEMON" = true ]; then
    use_phase_daemon_value="1"
fi

# Create temporary configmap with substituted value
temp_configmap=$(mktemp)
sed -e "s/USE_PHASE_DAEMON: \"[01]\"/USE_PHASE_DAEMON: \"${use_phase_daemon_value}\"/" \
    -e "s/SCHED_TYPE: \"fifo\"/SCHED_TYPE: \"${SCHEDULER_TYPE}\"/" \
    "$SCRIPT_DIR/03-configmap.yaml" > "$temp_configmap"
kubectl apply -f "$temp_configmap"
rm "$temp_configmap"
sleep 1

# Step 5: Create PV for logs
echo ""
echo "Step 5: Creating PersistentVolume for logs..."
echo "Note: PersistentVolume hostPath configured with PROJECT_ROOT=$PROJECT_ROOT"
export PROJECT_ROOT
perl -pe 's/\$PROJECT_ROOT/$ENV{PROJECT_ROOT}/g' "$SCRIPT_DIR/05-logs-pv.yaml" | kubectl apply -f -
sleep 1

# Step 6: Create PVC for logs
echo ""
echo "Step 6: Creating PersistentVolumeClaim for logs..."
kubectl apply -f "$SCRIPT_DIR/06-logs-pvc.yaml"
sleep 1

# Step 7: Create logger service
echo ""
echo "Step 7: Creating logger service..."
kubectl apply -f "$SCRIPT_DIR/04-logger-service.yaml"
sleep 1

# Step 7.5: Deploy Phase Daemon (if enabled)
if [ "$ENABLE_PHASE_DAEMON" = true ]; then
    echo ""
    echo "Step 7.5: Deploying Phase Daemon..."

    echo "  Creating Phase Daemon RBAC..."
    kubectl apply -f "$SCRIPT_DIR/07-phase-daemon-rbac.yaml"
    sleep 1

    echo "  Creating Phases ConfigMap..."
    kubectl apply -f "$PHASE_CONFIG_FILE"
    sleep 1

    echo "  Creating Phase Daemon DaemonSet..."
    sed "s|image: ghcr.io/snu-rtos/rtacc:phase-daemon|image: $PHASE_DAEMON_IMAGE|g" \
        "$SCRIPT_DIR/09-phase-daemon-daemonset.yaml" | kubectl apply -f -
    sleep 2

    echo "  Waiting for Phase Daemon DaemonSet..."
    kubectl rollout status daemonset/phase-daemon -n "$NAMESPACE" --timeout=60s || echo "[!] DaemonSet check skipped"
fi

# Step 8: Create logger deployment with core-id annotation
echo ""
echo "Step 8: Creating logger deployment..."

# Add core-id annotation to logger deployment
logger_core="${CORE_ASSIGNMENTS[logger]}"
temp_logger_yaml=$(mktemp)
sed '/^  template:$/,/^  [^ ]/ {
    /^    metadata:$/ a\      annotations:\n        core-id: "'"$logger_core"'"
}' "$SCRIPT_DIR/10-logger-deployment.yaml" > "$temp_logger_yaml"

kubectl apply -f "$temp_logger_yaml"
rm "$temp_logger_yaml"
sleep 2

# Step 9: Create all task deployments with core-id annotations
echo ""
echo "Step 9: Creating task deployments..."

if [ "$SCHEDULER_TYPE" = "deadline" ]; then
    if [ -d /sys/fs/cgroup/cpuset/rtacc-deadline ]; then
        "$PROJECT_ROOT/scripts/setup/rtacc-deadline-cpuset.sh" status
    else
        "$PROJECT_ROOT/scripts/setup/rtacc-deadline-cpuset.sh" apply
    fi
    "$PROJECT_ROOT/scripts/setup/rtacc-deadline-cpuset.sh" admission
elif [ -d /sys/fs/cgroup/cpuset/rtacc-deadline ]; then
    echo "  Restoring normal cpuset layout for FIFO core-id binding..."
    "$PROJECT_ROOT/scripts/setup/rtacc-deadline-cpuset.sh" rollback
fi

# Create temporary combined YAML file
combined_yaml=$(mktemp)
> "$combined_yaml"  # Empty the file

# Process all YAML files and combine them
for yaml_file in "$TASK_MANIFEST_DIR"/*-deployment.yaml; do
    if [ -f "$yaml_file" ]; then
        filename=$(basename "$yaml_file")
        core="${CORE_ASSIGNMENTS[$filename]}"

        annotation_key="core-id"
        if [ "$SCHEDULER_TYPE" = "deadline" ]; then
            annotation_key="scheduling.rtacc.io/deadline-core"
        fi

        echo "  Processing $filename with core $core..."

        if [ -z "$core" ]; then
            echo "    Warning: No core assignment for $filename, using default"
            cat "$yaml_file" >> "$combined_yaml"
        else
            # Add core-id annotation to template.metadata using sed
            sed '/^  template:$/,/^  [^ ]/ {
                /^    metadata:$/ a\      annotations:\n        '"$annotation_key"': "'"$core"'"
            }' "$yaml_file" >> "$combined_yaml"
        fi
        # Add YAML separator between documents
        echo "---" >> "$combined_yaml"
    fi
done

# Apply all at once
echo "  Applying all task deployments at once..."
kubectl apply -f "$combined_yaml"
rm "$combined_yaml"

echo ""
echo "=========================================="
echo "  Waiting for deployments to be ready"
echo "=========================================="
echo ""

TASKS=(logger "${TASKS[@]}")
TIMEOUT=120

for task in "${TASKS[@]}"; do
    echo -n "Waiting for deployment '$task'... "
    if kubectl rollout status deployment/"$task" -n "$NAMESPACE" --timeout="${TIMEOUT}s" 2>/dev/null; then
        echo "[✓]"
    else
        echo "[✗] (timeout or failed)"
    fi
done

echo ""
echo "=========================================="
echo "  Deployment Status"
echo "=========================================="
echo ""

echo "Namespace:"
kubectl get namespace "$NAMESPACE"

echo ""
echo "Services:"
kubectl get services -n "$NAMESPACE"

echo ""
echo "Deployments:"
kubectl get deployments -n "$NAMESPACE"

if [ "$ENABLE_PHASE_DAEMON" = true ]; then
    echo ""
    echo "DaemonSets:"
    kubectl get daemonsets -n "$NAMESPACE"
fi

echo ""
echo "Pods:"
kubectl get pods -n "$NAMESPACE" -o wide

echo ""
echo "=========================================="
echo "  Setup Complete"
echo "=========================================="
echo ""
echo "Useful commands:"
echo ""
echo "  Monitor pods:"
echo "    kubectl get pods -n $NAMESPACE -w"
echo ""
echo "  View logs:"
echo "    kubectl logs -n $NAMESPACE logger-<pod-id>"
echo ""
echo "  Describe pod (troubleshooting):"
echo "    kubectl describe pod -n $NAMESPACE <pod-name>"
echo ""
echo "  Undeploy:"
echo "    ./undeploy.sh"
echo ""
