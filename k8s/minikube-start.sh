#!/usr/bin/env bash
set -euo pipefail

# Start Minikube with recommended settings for local development
# Usage: ./k8s/minikube-start.sh

PROFILE="${MINIKUBE_PROFILE:-minikube}"

minikube start -p "$PROFILE" \
  --driver=docker \
  --cpus=2 \
  --memory=4096 \
  --addons=ingress \
  --addons=metrics-server

# Verify cluster
kubectl --context "$PROFILE" get nodes
kubectl --context "$PROFILE" rollout status deployment/metrics-server -n kube-system --timeout=180s
kubectl --context "$PROFILE" rollout status deployment/ingress-nginx-controller -n ingress-nginx --timeout=180s

echo "Minikube cluster is ready"
