#!/usr/bin/env bash
# Yalnızca yerel, seed yüklenmiş demo veya CI ortamı için.
set -euo pipefail
cd "$(dirname "$0")/.."
python3 scripts/smoke.py
