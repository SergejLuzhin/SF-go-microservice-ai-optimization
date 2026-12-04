#!/usr/bin/env bash
set -euo pipefail

REDIS_PASSWORD="$1"
NAMESPACE="${2:-go-service}"

REDIS_POD=$(kubectl get pods -n "$NAMESPACE" -l app.kubernetes.io/component=master -o jsonpath='{.items[0].metadata.name}')
if [ -z "$REDIS_POD" ]; then
  echo "FAIL: Redis pod not found in namespace $NAMESPACE"
  exit 1
fi

echo "Checking Redis pod: $REDIS_POD"
kubectl exec -n "$NAMESPACE" "$REDIS_POD" -- redis-cli -a "$REDIS_PASSWORD" ping

echo "Redis is healthy"
