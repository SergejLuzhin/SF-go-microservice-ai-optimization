#!/usr/bin/env bash
set -euo pipefail

# Start Minikube with recommended settings for local development
# Usage: ./k8s/minikube-start.sh

minikube start \
  --driver=docker \
  --cpus=2 \
  --memory=4096 \
  --addons=ingress \
  --addons=metrics-server

# Verify cluster
kubectl get nodes
kubectl get pods -n kube-system | grep -E 'ingress|metrics'

echo "Minikube cluster is ready"
