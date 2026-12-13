#!/usr/bin/env bash
# =============================================================================
# system_health.sh - Production Server Health Monitoring & Log Rotation Script
#
# Collects:
#   - CPU usage (%)
#   - Memory usage (%)
#   - Disk usage across all mounted filesystems (%)
#   - System load average (1m, 5m, 15m)
#   - Top 5 processes by memory consumption
#
# Exit Codes:
#   0 = Healthy (all metrics below warning thresholds)
#   1 = Warning (one or more metrics exceeded warning threshold)
#   2 = Critical (one or more metrics exceeded critical threshold)
# =============================================================================
set -euo pipefail

# Default thresholds and settings
CPU_WARN=90
MEM_WARN=85
DISK_WARN=80
CRIT_OFFSET=10          # Critical threshold = warn + 10% (capped at 99%)
LOG_FILE="health_log.txt"
MAX_LOG_BYTES=5242880   # 5 MiB log rotation threshold
MAX_ROTATIONS=3
JSON_OUTPUT=false

usage() {
  cat <<'EOF'
Usage: system_health.sh [OPTIONS]

Collects system health metrics, checks thresholds, rotates logs, and appends a
timestamped entry to health_log.txt (or JSON with --json).

Options:
  --cpu <percent>       CPU warning threshold (default: 90)
  --mem <percent>       Memory warning threshold (default: 85)
  --disk <percent>      Disk warning threshold (default: 80)
  --log-file <path>     Log file path (default: health_log.txt)
  --max-bytes <bytes>   Max log size before rotation (default: 5242880)
  --json                Output and log in JSON format
  -h, --help            Show this help message and exit

Exit Codes:
  0  Healthy
  1  Warning threshold exceeded
  2  Critical threshold exceeded (warn + 10% or >= 98%)
EOF
}

# Parse CLI flags
while [[ $# -gt 0 ]]; do
  case "$1" in
    --cpu)
      CPU_WARN="${2:?Missing value for --cpu}"
      shift 2
      ;;
    --mem)
      MEM_WARN="${2:?Missing value for --mem}"
      shift 2
      ;;
    --disk)
      DISK_WARN="${2:?Missing value for --disk}"
      shift 2
      ;;
    --log-file)
      LOG_FILE="${2:?Missing value for --log-file}"
      shift 2
      ;;
    --max-bytes)
      MAX_LOG_BYTES="${2:?Missing value for --max-bytes}"
      shift 2
      ;;
    --json)
      JSON_OUTPUT=true
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

# Rotate log file if it exceeds MAX_LOG_BYTES
rotate_logs() {
  local file="$1"
  if [[ ! -f "$file" ]]; then
    return 0
  fi

  local size
  size=$(wc -c < "$file")
  if (( size >= MAX_LOG_BYTES )); then
    local i
    for (( i = MAX_ROTATIONS; i >= 1; i-- )); do
      if [[ -f "${file}.${i}" ]]; then
        if (( i == MAX_ROTATIONS )); then
          rm -f "${file}.${i}"
        else
          mv -f "${file}.${i}" "${file}.$((i + 1))"
        fi
      fi
    done
    mv -f "$file" "${file}.1"
  fi
}

# Measure CPU usage % over a short 0.5s window using /proc/stat
get_cpu_usage() {
  local line1 line2
  read -r line1 < /proc/stat
  sleep 0.5
  read -r line2 < /proc/stat

  awk -v l1="$line1" -v l2="$line2" 'BEGIN {
    split(l1, a, /[[:space:]]+/)
    split(l2, b, /[[:space:]]+/)
    idle1 = a[5] + a[6]
    idle2 = b[5] + b[6]
    total1 = 0; total2 = 0
    for (i = 2; i <= 9; i++) {
      total1 += a[i]
      total2 += b[i]
    }
    diff_total = total2 - total1
    diff_idle = idle2 - idle1
    if (diff_total <= 0) {
      printf "0"
    } else {
      printf "%.0f", ((diff_total - diff_idle) / diff_total) * 100
    }
  }'
}

# Measure Memory usage % using /proc/meminfo
get_mem_usage() {
  awk '
    /^MemTotal:/     { total = $2 }
    /^MemAvailable:/ { avail = $2 }
    END {
      if (total > 0) {
        printf "%.0f", ((total - avail) / total) * 100
      } else {
        printf "0"
      }
    }
  ' /proc/meminfo
}

# Collect metrics
TIMESTAMP=$(date -u +"%Y-%m-%dT%H:%M:%SZ")
HOSTNAME_STR=$(hostname)
CPU_PCT=$(get_cpu_usage)
MEM_PCT=$(get_mem_usage)
LOAD_AVG=$(awk '{print $1", "$2", "$3}' /proc/loadavg)

# Collect disk usage across real mounted filesystems (exclude virtual filesystems)
DISK_REPORT=$(df -P -x tmpfs -x devtmpfs -x squashfs -x overlay 2>/dev/null | awk 'NR>1 {gsub(/%/,"",$5); printf "%s=%s%% ", $6, $5}')
MAX_DISK_PCT=$(df -P -x tmpfs -x devtmpfs -x squashfs -x overlay 2>/dev/null | awk 'NR>1 {gsub(/%/,"",$5); if ($5+0 > max) max=$5+0} END {print max+0}')

# Top 5 processes by memory usage
TOP_PROCS=$(ps -eo pid,comm,%mem,%cpu --sort=-%mem | awk 'NR>1 && NR<=6 {printf "%s(pid=%s,mem=%s%%,cpu=%s%%) ", $2, $1, $3, $4}')

# Evaluate thresholds and determine exit status (0=OK, 1=WARNING, 2=CRITICAL)
EXIT_CODE=0
ALERTS=()

check_metric() {
  local name="$1"
  local value="$2"
  local warn="$3"
  local crit=$(( warn + CRIT_OFFSET ))
  if (( crit > 98 )); then
    crit=98
  fi

  if (( value >= crit )); then
    ALERTS+=("[CRITICAL] ${name} usage at ${value}% (critical >= ${crit}%)")
    EXIT_CODE=2
  elif (( value >= warn )); then
    ALERTS+=("[WARNING] ${name} usage at ${value}% (warning >= ${warn}%)")
    if (( EXIT_CODE < 1 )); then
      EXIT_CODE=1
    fi
  fi
}

check_metric "CPU" "$CPU_PCT" "$CPU_WARN"
check_metric "Memory" "$MEM_PCT" "$MEM_WARN"
check_metric "Disk" "$MAX_DISK_PCT" "$DISK_WARN"

STATUS_LABEL="HEALTHY"
if (( EXIT_CODE == 1 )); then
  STATUS_LABEL="WARNING"
elif (( EXIT_CODE == 2 )); then
  STATUS_LABEL="CRITICAL"
fi

# Rotate logs before appending
rotate_logs "$LOG_FILE"

if [[ "$JSON_OUTPUT" == true ]]; then
  # Escape double quotes in string fields for valid JSON output
  SAFE_DISK=${DISK_REPORT//\"/\\\"}
  SAFE_PROCS=${TOP_PROCS//\"/\\\"}
  SAFE_ALERTS=""
  if (( ${#ALERTS[@]} > 0 )); then
    SAFE_ALERTS=$(printf '%s; ' "${ALERTS[@]}")
    SAFE_ALERTS=${SAFE_ALERTS//\"/\\\"}
  fi

  ENTRY=$(printf '{"timestamp":"%s","host":"%s","status":"%s","cpu_pct":%s,"mem_pct":%s,"max_disk_pct":%s,"load_avg":"%s","disks":"%s","top_processes":"%s","alerts":"%s"}' \
    "$TIMESTAMP" "$HOSTNAME_STR" "$STATUS_LABEL" "$CPU_PCT" "$MEM_PCT" "$MAX_DISK_PCT" "$LOAD_AVG" "$SAFE_DISK" "$SAFE_PROCS" "$SAFE_ALERTS")

  echo "$ENTRY" | tee -a "$LOG_FILE"
else
  {
    echo "=== [$TIMESTAMP] Host: $HOSTNAME_STR | Status: $STATUS_LABEL ==="
    echo "CPU: ${CPU_PCT}% | Memory: ${MEM_PCT}% | Max Disk: ${MAX_DISK_PCT}% | Load Avg: ${LOAD_AVG}"
    echo "Disks: ${DISK_REPORT}"
    echo "Top 5 Memory Processes: ${TOP_PROCS}"
    if (( ${#ALERTS[@]} > 0 )); then
      for alert in "${ALERTS[@]}"; do
        echo "$alert"
      done
    fi
    echo ""
  } | tee -a "$LOG_FILE"
fi

exit "$EXIT_CODE"
