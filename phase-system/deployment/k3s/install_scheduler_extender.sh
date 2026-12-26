#!/bin/sh
set -eu

usage() {
    echo "usage: $0 --prepare [--restart-k3s]" >&2
    exit 64
}

[ "${1:-}" = "--prepare" ] || usage
restart=false
[ "${2:-}" != "--restart-k3s" ] || restart=true
[ "$#" -le 2 ] || usage
[ "$(id -u)" -eq 0 ] || { echo "must run as root" >&2; exit 1; }

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
config_dir=/etc/rancher/k3s
dropin_dir=$config_dir/config.yaml.d
scheduler_target=$config_dir/rtacc-kube-scheduler.yaml
dropin_target=$dropin_dir/90-rtacc-scheduler.yaml
backup_dir=$config_dir/rtacc-scheduler-backup-$(date +%Y%m%d_%H%M%S)

mkdir -p "$dropin_dir" "$backup_dir"
[ ! -e "$scheduler_target" ] || cp -a "$scheduler_target" "$backup_dir/"
[ ! -e "$dropin_target" ] || cp -a "$dropin_target" "$backup_dir/"
install -m 0644 "$script_dir/kube-scheduler-config.yaml" "$scheduler_target"
install -m 0644 "$script_dir/90-rtacc-scheduler.yaml" "$dropin_target"

echo "Prepared scheduler extender configuration. Backup: $backup_dir"
echo "Extender must be healthy on http://127.0.0.1:19444 before managed tasks are created."
if [ "$restart" = true ]; then
    systemctl restart k3s
    systemctl is-active --quiet k3s
    echo "k3s restarted successfully"
else
    echo "k3s was not restarted; rerun with --restart-k3s after static validation."
fi
